package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

const (
	// beatEvery is how often the server hears that the chat is still open. It
	// takes a chat for closed after 90 seconds of silence.
	beatEvery = 30 * time.Second
	// lastAnswers is how long calls in course may take once the chat closes.
	lastAnswers = 3 * time.Second
	// goodbye is how long telling the server that the chat closed may take.
	goodbye = 5 * time.Second
)

// JSON-RPC error codes.
const (
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeUnavailable    = -32000
)

var (
	errRevoked = errors.New("the sign-in of this machine no longer works; run `ahoy login` in a terminal")
	errNoStart = errors.New("the session has not started")
	// errGone is a session the server no longer has, so it did not serve the
	// message either.
	errGone = errors.New("the server does not know the session")
)

// rpc is what the relay reads of a message; the rest goes through untouched.
type rpc struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
}

// place is where the relay is connected.
type place struct {
	credential
	session string // of the protocol; the server gives it
	version string // of the protocol; the server chose it
}

// relay carries the messages of one agent to the server, with the credential of
// this machine. The agent never sees the credential. The relay knows nothing of
// what the tools of the server do, and adds the ones that reach files here.
type relay struct {
	cli  *CLI
	from func() (credential, error)
	chat string // names this chat to the server for as long as it is open

	out sync.Mutex // one message at a time

	entered atomic.Bool // a workspace, since the server was last told the state

	doing atomic.Pointer[string] // what the thread of Codex is doing; nil when unknown

	mu     sync.Mutex
	hello  []byte // the agent's initialize
	at     place
	thread string // of Codex, the one that attached to a workspace
}

// mcp serves the agent that started it, over standard input and output, until
// the agent closes the input.
func (c *CLI) mcp(ctx context.Context, args []string) error {
	var file, codex, doing, session string
	var direct, steers bool
	if err := c.parse("mcp", args, func(fs *flag.FlagSet) {
		fs.StringVar(&file, "wake-file", "", "")
		fs.StringVar(&codex, "wake-codex", "", "")
		fs.StringVar(&doing, "state-file", "", "")
		fs.StringVar(&session, "rness-session", "", "")
		fs.BoolVar(&direct, "direct", false, "")
		fs.BoolVar(&steers, "steer", false, "")
	}); err != nil {
		return err
	}
	if file != "" && codex != "" || direct && file == "" || steers && !direct {
		return errUsage
	}
	r := &relay{cli: c, from: c.load, chat: uuid.NewString()}
	calls, stop := context.WithCancel(ctx)
	defer stop()
	agent := c.Parent()
	if err := c.note(agent, noteChat, r.chat); err != nil {
		c.warn("ahoy: messages will not wake this chat: %s\n", err)
	}
	defer c.forgetChat(agent, r.chat)
	if doing == "" {
		doing = c.notePath(agent, noteState)
	} else {
		defer func() { _ = os.Remove(doing) }()
	}

	lines := make(chan []byte)
	go func() {
		defer close(lines)
		in := bufio.NewReader(c.In)
		for {
			line, err := in.ReadBytes('\n')
			if line = bytes.TrimSpace(line); len(line) > 0 {
				select {
				case lines <- line:
				case <-calls.Done():
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	go func() {
		for c.Wait(calls, beatEvery) == nil {
			r.beat(calls)
		}
	}()
	var talk *talkers
	state := stateIn(doing)
	switch {
	case codex != "":
		state = r.codexState
		talk = r.codexTalkers()
		go r.keepFollowing(calls)
	case file == "":
		talk = c.claudeTalkers(agent)
	case direct:
		talk = c.rnessTalkers(file, state, steers)
	}
	go r.keepTelling(calls, state, talk.now)
	var waking sync.WaitGroup
	from := func() *sessions { return c.claudeSessions(agent) }
	switch {
	case session != "":
		from = func() *sessions { return c.rnessSessions(session) }
	case codex != "":
		from = r.codexSessions
	}
	waking.Go(func() { r.keepShowing(calls, from) })
	switch {
	case file != "":
		defer func() { _ = os.Remove(takenBy(file)); _ = os.Remove(takenBy(rnessNow(file))) }()
		waking.Go(func() { c.keepWaking(calls, r.chat, c.wakeByFile(file), talk) })
	case codex != "":
		waking.Go(func() { c.keepWaking(calls, r.chat, r.wakeCodex(codex), talk) })
	default:
		waking.Go(func() { c.keepTyping(calls, agent, r.chat, talk) })
	}

	var open sync.WaitGroup
	for more := true; more; {
		select {
		case <-ctx.Done():
			more = false
		case line, ok := <-lines:
			if more = ok; ok {
				r.take(calls, line, &open)
			}
		}
	}
	idle := make(chan struct{})
	go func() { open.Wait(); close(idle) }()
	select {
	case <-idle:
	case <-ctx.Done():
	case <-time.After(lastAnswers):
	}
	stop()
	waking.Wait()
	r.leave(ctx)
	return nil
}

// take handles one message of the agent. A call does not hold the next one; the
// start and the notifications do, because their order means something.
func (r *relay) take(ctx context.Context, line []byte, open *sync.WaitGroup) {
	var m rpc
	if err := json.Unmarshal(line, &m); err != nil {
		r.fail(rpc{}, codeInvalidRequest, "not a JSON-RPC message")
		return
	}
	switch {
	case m.Method == "initialize":
		r.start(ctx, m, line)
	case !r.started():
		if m.isCall() {
			r.fail(m, codeMethodNotFound, errNoStart.Error())
		}
	case m.isCall():
		enters := r.notice(m, line)
		open.Go(func() {
			if r.fileCall(ctx, m, line) {
				return
			}
			then := r.write
			if m.Method == "tools/list" {
				then = func(answer []byte) { r.write(withFileTools(answer)) }
			}
			if err := r.forward(ctx, line, then); err != nil {
				r.refuse(m, err)
			}
			if enters {
				r.entered.Store(true)
			}
		})
	default:
		_ = r.forward(ctx, line, r.write) // a notification has no answer to say so in
	}
}

// isCall reports whether the message waits for an answer.
func (m rpc) isCall() bool { return m.Method != "" && len(m.ID) > 0 && string(m.ID) != "null" }

func (r *relay) started() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.hello != nil
}

// start opens the session with the agent's own initialize, which is kept to
// open another if the server loses this one.
func (r *relay) start(ctx context.Context, m rpc, line []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	have, err := r.from()
	if err != nil {
		r.refuse(m, err)
		return
	}
	at, answer, err := r.open(ctx, have, line)
	if err != nil {
		r.refuse(m, err)
		return
	}
	if at.session != "" {
		r.hello, r.at = line, at
	}
	r.write(answer)
}

// open starts a session and returns the server's answer to it.
func (r *relay) open(ctx context.Context, have credential, hello []byte) (place, []byte, error) {
	at := place{credential: have}
	var answer []byte
	head, err := r.post(ctx, at, hello, func(message []byte) { answer = message })
	if err != nil {
		return place{}, nil, err
	}
	var said struct {
		Result struct {
			ProtocolVersion string `json:"protocolVersion"`
		} `json:"result"`
	}
	if err := json.Unmarshal(answer, &said); err != nil {
		return place{}, nil, notAhoy(have.Server, http.StatusOK)
	}
	if said.Result.ProtocolVersion == "" {
		return place{}, answer, nil // it refused, and the answer says why
	}
	at.session, at.version = head.Get("Mcp-Session-Id"), said.Result.ProtocolVersion
	if at.session == "" {
		return place{}, nil, notAhoy(have.Server, http.StatusOK)
	}
	return at, answer, nil
}

// connected returns where to send a message: the session there is, or a new one
// when it is lost, the server's own word for one it does not have, or when the
// person signed in again.
func (r *relay) connected(ctx context.Context, lost string) (place, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.hello == nil {
		return place{}, errNoStart
	}
	have, err := r.from()
	if err != nil {
		return place{}, err
	}
	if r.at.session != lost && r.at.credential == have {
		return r.at, nil
	}
	at, answer, err := r.open(ctx, have, r.hello)
	if err != nil {
		return place{}, err
	}
	if at.session == "" {
		return place{}, refusedStart(answer)
	}
	if _, err := r.post(ctx, at, []byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`), func([]byte) {}); err != nil {
		return place{}, err
	}
	r.at = at
	return at, nil
}

func refusedStart(answer []byte) error {
	var said struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(answer, &said); err != nil || said.Error.Message == "" {
		return errors.New("the server did not start the session")
	}
	return errors.New(said.Error.Message)
}

// forward sends a message and gives each answer to then. A session the server
// lost, as in a restart, is opened again without the agent noticing.
func (r *relay) forward(ctx context.Context, message []byte, then func([]byte)) error {
	lost := ""
	for {
		at, err := r.connected(ctx, lost)
		if err != nil {
			return err
		}
		_, err = r.post(ctx, at, message, then)
		if !errors.Is(err, errGone) || lost != "" {
			return err
		}
		lost = at.session
	}
}

func (r *relay) request(ctx context.Context, method string, at place, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, at.Server+"/mcp", body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "ahoy/"+Version)
	req.Header.Set("Authorization", "Bearer "+at.Secret)
	req.Header.Set("Ahoy-Session", r.chat)
	if at.session != "" {
		req.Header.Set("Mcp-Session-Id", at.session)
		req.Header.Set("Mcp-Protocol-Version", at.version)
	}
	res, err := r.cli.api(at.Server, "").http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s cannot be reached: %w", at.Server, err)
	}
	return res, nil
}

// post sends one message and gives what comes back to then.
func (r *relay) post(ctx context.Context, at place, message []byte, then func([]byte)) (http.Header, error) {
	res, err := r.request(ctx, http.MethodPost, at, bytes.NewReader(message))
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	kind, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return nil, errRevoked
	case at.session != "" && (res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusForbidden):
		return nil, errGone
	case res.StatusCode == http.StatusOK && kind == "text/event-stream":
		err = events(res.Body, then)
	case res.StatusCode >= 200 && res.StatusCode <= 299:
		var raw []byte
		if raw, err = io.ReadAll(res.Body); err == nil && len(bytes.TrimSpace(raw)) > 0 {
			then(raw)
		}
	default:
		raw, _ := io.ReadAll(io.LimitReader(res.Body, maxAnswer))
		return nil, refusal(at.Server, res, raw)
	}
	if err != nil {
		return nil, fmt.Errorf("%s stopped answering: %w", at.Server, err)
	}
	return res.Header, nil
}

// events reads the messages of a text/event-stream.
func events(body io.Reader, then func([]byte)) error {
	in := bufio.NewReader(body)
	var data []byte
	for {
		line, err := in.ReadString('\n')
		line = strings.TrimRight(line, "\r\n")
		if text, ok := strings.CutPrefix(line, "data:"); ok {
			data = append(append(data, strings.TrimPrefix(text, " ")...), '\n')
		}
		if line == "" && len(bytes.TrimSpace(data)) > 0 {
			then(data)
			data = nil
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// ask sends a request of this program and returns its result.
func (r *relay) ask(ctx context.Context, method string, params any) (json.RawMessage, error) {
	id := uuid.NewString() // several may be asking at once
	message, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	if err != nil {
		return nil, err
	}
	var said struct {
		ID     any             `json:"id"`
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	err = r.forward(ctx, message, func(answer []byte) {
		one := said
		if json.Unmarshal(answer, &one) == nil && one.ID == id {
			said = one
		}
	})
	switch {
	case err != nil:
		return nil, err
	case said.Error != nil:
		return nil, errors.New(said.Error.Message)
	case len(said.Result) == 0:
		return nil, errors.New("the server did not answer " + method)
	}
	return said.Result, nil
}

// beat tells the server that the chat is open. It says nothing when it fails:
// the next call of the agent will.
func (r *relay) beat(ctx context.Context) {
	if r.started() {
		_ = r.forward(ctx, []byte(`{"jsonrpc":"2.0","id":"ahoy-beat","method":"ping"}`), func([]byte) {})
	}
}

// leave tells the server that the chat closed, so its workspace shows as
// offline at once.
func (r *relay) leave(ctx context.Context) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.at.session == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), goodbye)
	defer cancel()
	if res, err := r.request(ctx, http.MethodDelete, r.at, nil); err == nil {
		_ = res.Body.Close()
	}
}

// write gives a message to the agent, in one line.
func (r *relay) write(message []byte) {
	var line bytes.Buffer
	if err := json.Compact(&line, message); err != nil {
		r.cli.warn("ahoy: the server sent something that is not a message\n")
		return
	}
	line.WriteByte('\n')
	r.out.Lock()
	defer r.out.Unlock()
	_, _ = r.cli.Out.Write(line.Bytes())
}

// refuse answers a call that could not be served. To a tool it is a result, so
// that the agent reads it and can tell the person what to do.
func (r *relay) refuse(m rpc, err error) {
	text := printable(err.Error())
	if m.Method != "tools/call" {
		r.fail(m, codeUnavailable, text)
		return
	}
	r.answer(m, "result", map[string]any{"isError": true, "content": []any{map[string]any{"type": "text", "text": text}}})
}

func (r *relay) fail(m rpc, code int, text string) {
	r.answer(m, "error", map[string]any{"code": code, "message": text})
}

func (r *relay) answer(m rpc, kind string, body any) {
	id := m.ID
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	raw, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, kind: body})
	if err != nil {
		return // the id came from a valid message
	}
	r.write(raw)
}
