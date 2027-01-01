package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	// reachLimit is how long a tool may take to say what it has. A conversation
	// waits for that at most, once, so a tool that hangs does not silence the bot.
	reachLimit = 10 * time.Second
	// callLimit is how long one use of it may take.
	callLimit = 5 * time.Minute
	// lookOver is how often a tool that works is asked again what it has, and
	// lookBroken how often one that does not is tried.
	lookOver   = 30 * time.Minute
	lookBroken = 2 * time.Minute
	// renewWait is how long a use waits for an access that was refused to be
	// renewed.
	renewWait = 12 * time.Second
	// maxListed is how many pages of tools are read.
	maxListed = 50
	// maxTold is how much of the instructions of a tool goes to the model.
	maxTold = 8 << 10
)

// How it went with a tool, as the server takes it.
const (
	toolWorks       = "ok"
	toolDenied      = "denied"
	toolUnreachable = "unreachable"
)

var (
	errDenied = errors.New("it does not take the access it was given")
	// errForbidden is also said of one use, when the access is good for others.
	errForbidden = fmt.Errorf("%w for this", errDenied)
)

// lent is a tool that the bot was given in Ahoy, with its access.
type lent struct {
	ID      string            `json:"id"`
	Title   string            `json:"title"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
	At      string            `json:"at"`
	// Fresh changes when Ahoy renews the access of an account. Only the headers do
	// with it.
	Fresh string `json:"fresh,omitempty"`
	// Rules are nil from a server that has none.
	Rules *allowed `json:"rules,omitempty"`
}

// kit is what the bot was given. Its program never gets the address or the
// access of a tool: it asks this one, which asks the tool.
type kit struct {
	cli    *CLI
	server func() (*api, error)
	http   *http.Client
	loaded chan struct{} // closed once it is known what there is, or that it cannot be
	// decided takes what the person in charge answered.
	decided func(context.Context, answeredCall)

	mu   sync.Mutex
	has  map[string]*gadget
	mark string
}

func newKit(c *CLI, server func() (*api, error)) *kit {
	// Its access goes to its address and to no other, so a redirect is not
	// followed. How long each request may take is said with it.
	hc := *c.api("", "").http
	hc.Timeout = 0
	return &kit{cli: c, server: server, http: &hc, loaded: make(chan struct{}), has: map[string]*gadget{}}
}

// keep follows what the bot is given until ctx ends.
func (k *kit) keep(ctx context.Context) {
	first := sync.OnceFunc(func() { close(k.loaded) })
	defer first()
	for {
		pause := lookAgain
		if err := k.look(ctx); err != nil {
			pause = tryAgain
			if isStatus(err, http.StatusNotFound) {
				pause = lookPlace // a server from before there were any
			}
		}
		first()
		if k.cli.Wait(ctx, pause) != nil {
			return
		}
	}
}

// look asks what the bot has, which answers once it changes.
func (k *kit) look(ctx context.Context) error {
	server, err := k.server()
	if err != nil {
		return err
	}
	var now struct {
		Mark  string         `json:"mark"`
		Items []lent         `json:"items"`
		Calls []answeredCall `json:"calls"`
	}
	k.mu.Lock()
	have := k.mark
	k.mu.Unlock()
	if err := server.call(ctx, http.MethodGet, "/mcp/tools?rules=1&have="+url.QueryEscape(have), nil, &now); err != nil {
		return err
	}
	if now.Mark == have {
		return nil
	}
	k.take(ctx, now.Mark, now.Items)
	for _, c := range now.Calls {
		k.decided(ctx, c)
	}
	return nil
}

func (k *kit) take(ctx context.Context, mark string, items []lent) {
	k.mu.Lock()
	defer k.mu.Unlock()
	next := map[string]*gadget{}
	for _, l := range items {
		if had := k.has[l.ID]; had != nil && had.At == l.At {
			had.renew(l)
			had.rule(l)
			next[l.ID] = had
			continue
		}
		g := &gadget{lent: l, kit: k, tried: make(chan struct{}), fresh: make(chan struct{}), http: k.http}
		var alive context.Context
		alive, g.leave = context.WithCancel(ctx)
		next[l.ID] = g
		go g.keep(alive)
	}
	for id, had := range k.has {
		if next[id] != had {
			had.leave()
		}
	}
	k.has, k.mark = next, mark
}

// again makes the server repeat what there is, in a while.
func (k *kit) again() {
	time.AfterFunc(tryAgain, func() {
		k.mu.Lock()
		defer k.mu.Unlock()
		k.mark = ""
	})
}

// all returns what there is, always in the same order.
func (k *kit) all() []*gadget {
	k.mu.Lock()
	defer k.mu.Unlock()
	out := make([]*gadget, 0, len(k.has))
	for _, id := range slices.Sorted(maps.Keys(k.has)) {
		out = append(out, k.has[id])
	}
	return out
}

func (k *kit) one(id string) *gadget {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.has[id]
}

// addresses returns where a conversation finds the tools that work. It waits
// for the ones that were not tried yet, for a while.
func (k *kit) addresses(ctx context.Context, base, secret string) []mcpAddress {
	ctx, cancel := context.WithTimeout(ctx, reachLimit)
	defer cancel()
	wait := func(done <-chan struct{}) {
		select {
		case <-done:
		case <-ctx.Done():
		}
	}
	wait(k.loaded)
	out, names := []mcpAddress{}, map[string]bool{"ahoy": true}
	for _, g := range k.all() {
		wait(g.tried)
		mark, ok := g.shape()
		if !ok {
			continue
		}
		name := toolName(g.Title)
		for n := 2; names[name]; n++ {
			name = fmt.Sprintf("%s_%d", toolName(g.Title), n)
		}
		names[name] = true
		out = append(out, mcpAddress{Name: name, URL: base + "/tools/" + g.ID, Secret: secret, Mark: mark})
	}
	return out
}

// toolName is the name of a tool as programs take it, which put it before those
// of what it has.
func toolName(title string) string {
	out := strings.Trim(strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			return r
		}
		return '_'
	}, strings.ToLower(title)), "_")
	for strings.Contains(out, "__") {
		out = strings.ReplaceAll(out, "__", "_")
	}
	if out == "" {
		return "tool"
	}
	return strings.TrimRight(out[:min(len(out), 24)], "_")
}

// gadget is one tool: an MCP server somewhere else.
type gadget struct {
	lent
	kit   *kit
	http  *http.Client
	leave context.CancelFunc
	tried chan struct{} // closed after the first time

	opening sync.Mutex // one at a time says hello

	mu       sync.Mutex
	at       foreign
	listed   bool
	tools    []json.RawMessage
	guide    string
	told     string // the last state the server knows of
	toldWhat string
	fresh    chan struct{} // closed when the access is renewed
}

// renew takes the headers of a renewed access.
func (g *gadget) renew(l lent) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.Fresh == l.Fresh {
		return
	}
	g.Fresh, g.Headers, g.told = l.Fresh, l.Headers, ""
	close(g.fresh)
	g.fresh = make(chan struct{})
}

// access returns the headers, which access they are, and what closes when there
// is another.
func (g *gadget) access() (map[string]string, string, <-chan struct{}) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.Headers, g.Fresh, g.fresh
}

// foreign is the session that a tool gave.
type foreign struct {
	open             bool
	session, version string
}

// keep asks the tool what it has, from time to time.
func (g *gadget) keep(ctx context.Context) {
	first := sync.OnceFunc(func() { close(g.tried) })
	defer first()
	for {
		_, used, fresh := g.access()
		err := g.list(ctx)
		first()
		if ctx.Err() != nil {
			return
		}
		g.tell(ctx, used, err)
		pause := lookOver
		if err != nil {
			pause = lookBroken
		}
		g.rest(ctx, fresh, pause)
		if ctx.Err() != nil {
			return
		}
	}
}

// rest waits, or less when the access is renewed.
func (g *gadget) rest(ctx context.Context, fresh <-chan struct{}, pause time.Duration) {
	ctx, wake := context.WithCancel(ctx)
	defer wake()
	go func() {
		select {
		case <-fresh:
			wake()
		case <-ctx.Done():
		}
	}()
	_ = g.kit.cli.Wait(ctx, pause)
}

// list learns what it has. One that worked keeps what it had when this fails.
func (g *gadget) list(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, reachLimit)
	defer cancel()
	tools, cursor := []json.RawMessage{}, ""
	for range maxListed {
		in := map[string]any{}
		if cursor != "" {
			in["cursor"] = cursor
		}
		raw, err := g.ask(ctx, "tools/list", in)
		if err != nil {
			return err
		}
		var page struct {
			Tools []json.RawMessage `json:"tools"`
			Next  string            `json:"nextCursor"`
		}
		if err := json.Unmarshal(raw, &page); err != nil {
			return errors.New("it does not say what it has as the protocol asks")
		}
		tools = append(tools, page.Tools...)
		if cursor = page.Next; cursor == "" {
			break
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.tools, g.listed = tools, true
	return nil
}

// shape says what the tool has, which is news for a program when it changes. It
// reports false for one that never worked.
func (g *gadget) shape() (string, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.listed {
		return "", false
	}
	sum := sha256.New()
	_, _ = io.WriteString(sum, g.At)
	for _, t := range g.seen() {
		_, _ = sum.Write(t)
	}
	return hex.EncodeToString(sum.Sum(nil)[:12]), true
}

// tell says in Ahoy how it went with an access, when that is news, and whether
// it was.
func (g *gadget) tell(ctx context.Context, used string, went error) bool {
	state := toolWorks
	switch {
	case errors.Is(went, errDenied):
		state = toolDenied
	case went != nil:
		state = toolUnreachable
	}
	g.mu.Lock()
	many := len(g.tools)
	news := g.told != state
	actions, ruled := g.actions(), g.Rules != nil
	said, _ := json.Marshal(actions)
	what := fmt.Sprintf("%d %s", many, said)
	same := !news && g.toldWhat == what || g.Fresh != used
	g.mu.Unlock()
	if same {
		return false
	}
	if news && went != nil {
		g.kit.cli.warn("ahoy: %s does not work: %s\n", g.Title, went)
	}
	server, err := g.kit.server()
	if err == nil {
		report := map[string]any{"id": g.ID, "at": g.At, "state": state, "tools": many}
		if ruled && went == nil {
			report["actions"] = actions
		}
		if used != "" { // only an access that is renewed has it
			report["fresh"] = used
		}
		err = server.call(ctx, http.MethodPost, "/mcp/tools", report, nil)
	}
	if err != nil {
		return false // it is told the next time
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.Fresh == used {
		g.told, g.toldWhat = state, what
	}
	return true
}

// answer is what the program of the bot gets when it asks this tool.
func (g *gadget) answer(ctx context.Context, in *conversation, method string, params json.RawMessage) (any, error) {
	switch method {
	case "initialize":
		var hello struct {
			Version string `json:"protocolVersion"`
		}
		if json.Unmarshal(params, &hello) != nil || hello.Version == "" {
			return nil, errParams
		}
		out := map[string]any{
			"protocolVersion": hello.Version, "capabilities": map[string]any{"tools": map[string]any{}},
			"serverInfo": map[string]any{"name": toolName(g.Title), "title": g.Title, "version": Version},
		}
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.guide != "" {
			out["instructions"] = g.guide
		}
		return out, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		g.mu.Lock()
		defer g.mu.Unlock()
		return map[string]any{"tools": g.seen()}, nil
	case "tools/call":
		var call toolCall
		if json.Unmarshal(params, &call) != nil {
			return nil, errParams
		}
		return g.try(ctx, in, call)
	}
	return nil, errNoMethod
}

// use calls something it has. What goes wrong is told to the model in words it
// can pass on, without what the tool said of itself.
func (g *gadget) use(ctx context.Context, name string, call any) (any, error) {
	g.mu.Lock()
	known := slices.ContainsFunc(g.tools, func(raw json.RawMessage) bool { return nameOf(raw) == name })
	g.mu.Unlock()
	if !known {
		return toolText("there is no tool "+printable(name)+" in "+g.Title, true), nil
	}
	ctx, cancel := context.WithTimeout(ctx, callLimit)
	defer cancel()
	_, used, fresh := g.access()
	result, err := g.ask(ctx, "tools/call", call)
	if errors.Is(err, errDenied) && !errors.Is(err, errForbidden) && used != "" && g.tell(ctx, used, err) {
		// Ahoy may be able to renew it. A request that was not let in did nothing.
		wait := time.NewTimer(renewWait)
		defer wait.Stop()
		select {
		case <-fresh:
			_, used, _ = g.access()
			result, err = g.ask(ctx, "tools/call", call)
		case <-wait.C:
		case <-ctx.Done():
		}
	}
	var said *saidNo
	switch {
	case err == nil:
		g.tell(ctx, used, nil)
		return result, nil
	case errors.As(err, &said):
		g.tell(ctx, used, nil) // it works, and refused this
		return toolText(printable(said.why), true), nil
	case errors.Is(err, errForbidden):
		return toolText("the access that this bot was given to "+g.Title+" is not enough for this. The person in charge of the bot can give it another one in Ahoy, in its settings.", true), nil
	case errors.Is(err, errDenied):
		g.tell(ctx, used, err)
		return toolText(g.Title+" does not take the access that this bot was given. The person in charge of the bot has to change it in Ahoy, in its settings.", true), nil
	case ctx.Err() != nil:
		return toolText(g.Title+" took too long to answer. It may have done what you asked: check before you ask again.", true), nil
	}
	g.tell(ctx, used, err)
	return toolText(g.Title+" cannot be reached right now. It may work later.", true), nil
}

// saidNo is an error of the protocol: the tool answered, and refuses.
type saidNo struct{ why string }

func (e *saidNo) Error() string { return "it refused: " + e.why }

// errForgot is a tool that does not know the session any more.
var errForgot = errors.New("it does not know the session")

// ask makes a request, in a session that it opens when there is none.
func (g *gadget) ask(ctx context.Context, method string, params any) (json.RawMessage, error) {
	for again := false; ; again = true {
		at, err := g.enter(ctx)
		if err != nil {
			return nil, err
		}
		result, _, err := g.post(ctx, at, method, params)
		if !errors.Is(err, errForgot) || again {
			return result, err
		}
		g.mu.Lock()
		if g.at == at {
			g.at = foreign{}
		}
		g.mu.Unlock()
	}
}

// enter returns the open session, or opens one.
func (g *gadget) enter(ctx context.Context) (foreign, error) {
	g.opening.Lock()
	defer g.opening.Unlock()
	g.mu.Lock()
	at := g.at
	g.mu.Unlock()
	if at.open {
		return at, nil
	}
	// The others wait for this one.
	ctx, cancel := context.WithTimeout(ctx, reachLimit)
	defer cancel()
	raw, session, err := g.post(ctx, foreign{}, "initialize", map[string]any{
		"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "ahoy", "version": Version},
	})
	if err != nil {
		return at, err
	}
	var hello struct {
		Version string `json:"protocolVersion"`
		Guide   string `json:"instructions"`
	}
	if err := json.Unmarshal(raw, &hello); err != nil || hello.Version == "" {
		return at, errors.New("it does not speak the protocol of MCP")
	}
	at = foreign{open: true, session: session, version: hello.Version}
	if _, _, err := g.post(ctx, at, "notifications/initialized", nil); err != nil {
		return at, err
	}
	if len(hello.Guide) > maxTold {
		hello.Guide = strings.ToValidUTF8(hello.Guide[:maxTold], "")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.at, g.guide = at, hello.Guide
	return at, nil
}

// post sends one message and returns its result, and the session it is given. A
// notification has no result.
func (g *gadget) post(ctx context.Context, at foreign, method string, params any) (json.RawMessage, string, error) {
	message := map[string]any{"jsonrpc": "2.0", "method": method}
	id := ""
	if !strings.HasPrefix(method, "notifications/") {
		id = uuid.NewString()
		message["id"], message["params"] = id, params
	}
	body, err := json.Marshal(message)
	if err != nil {
		return nil, "", err
	}
	// Some leave the answer open after the result, which is all that is waited for.
	ctx, done := context.WithCancel(ctx)
	defer done()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.URL, bytes.NewReader(body))
	if err != nil {
		return nil, "", errors.New("its address is not valid")
	}
	headers, _, _ := g.access()
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", "ahoy/"+Version)
	}
	if at.session != "" {
		req.Header.Set("Mcp-Session-Id", at.session)
	}
	if at.version != "" {
		req.Header.Set("Mcp-Protocol-Version", at.version)
	}
	res, err := g.http.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = res.Body.Close() }()
	switch s := res.StatusCode; {
	case s == http.StatusUnauthorized:
		return nil, "", errDenied
	case s == http.StatusForbidden:
		return nil, "", errForbidden
	case at.session != "" && (s == http.StatusNotFound || s == http.StatusBadRequest):
		return nil, "", errForgot
	case s < 200 || s > 299:
		// GitHub says this of a key that was not copied whole.
		why, _ := io.ReadAll(io.LimitReader(res.Body, maxAnswer))
		if s == http.StatusBadRequest && bytes.Contains(bytes.ToLower(why), []byte("authorization")) {
			return nil, "", errDenied
		}
		return nil, "", fmt.Errorf("it answered %d", s)
	case id == "":
		return nil, "", nil
	}
	var said struct {
		ID     any             `json:"id"`
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	found := false
	hear := func(raw []byte) {
		one := said
		if !found && json.Unmarshal(raw, &one) == nil && one.ID == id {
			said, found = one, true
			done()
		}
	}
	whole := io.LimitReader(res.Body, maxCall)
	if kind, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type")); kind == "text/event-stream" {
		err = events(whole, hear)
	} else {
		var raw []byte
		if raw, err = io.ReadAll(whole); err == nil {
			hear(raw)
		}
	}
	switch {
	case !found && err != nil:
		return nil, "", err
	case !found:
		return nil, "", errors.New("it did not answer as the protocol asks, or its answer is too long")
	case said.Error != nil:
		return nil, "", &saidNo{said.Error.Message}
	case len(said.Result) == 0:
		return nil, "", errors.New("its answer is empty")
	}
	return said.Result, res.Header.Get("Mcp-Session-Id"), nil
}
