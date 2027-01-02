package cli_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// pretendVar makes the test binary be a program that speaks ACP. Its value says
// how it behaves.
const pretendVar = "PRETEND_ACP"

func TestMain(m *testing.M) {
	if how := os.Getenv(pretendVar); how != "" {
		pretendProgram(how)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type tools struct {
	url, secret string
	lent        map[string]tools // by name
}

// pretendProgram answers with the tools it is given, following the last prompt:
//
//	say X      replies X
//	silent     replies nothing the first time, and "late" when reminded
//	env        replies what it sees of Ahoy in its environment
//	guide      replies its AGENTS.md
//	die        ends the first time it is asked
//	ask        asks for a permission, and replies what it was told
//	list       replies the names of its tools
//	lent       replies the names of the tools it was given, and what each has
//	use X Y    replies what the tool Y of X answers
//	slow       replies after a while
//	work       tells what it does before it answers, and chatter tells too much
//	stuck      never ends
//	hold       waits for a file called go, and replies all it was told by then
//
// One that is "steers" takes what it is told in the middle of a turn.
func pretendProgram(how string) {
	sessions := map[string]tools{}
	var turning sync.Map // what each session was told in its turn
	var stops sync.Map   // of each session that runs until it is cancelled
	var out sync.Mutex
	send := func(v any) {
		raw, _ := json.Marshal(v)
		out.Lock()
		defer out.Unlock()
		_, _ = os.Stdout.Write(append(raw, '\n'))
	}
	permission := make(chan string, 1)
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(nil, 1<<20)
	for in.Scan() {
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Result struct {
				Outcome struct {
					OptionID string `json:"optionId"`
				} `json:"outcome"`
			} `json:"result"`
			Params struct {
				SessionID  string `json:"sessionId"`
				MCPServers []struct {
					Name    string `json:"name"`
					URL     string `json:"url"`
					Headers []struct {
						Value string `json:"value"`
					} `json:"headers"`
				} `json:"mcpServers"`
				Prompt []struct {
					Text string `json:"text"`
				} `json:"prompt"`
			} `json:"params"`
		}
		if json.Unmarshal(in.Bytes(), &m) != nil {
			continue
		}
		answer := func(result any) { send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": result}) }
		enter := func(id string) {
			s := m.Params.MCPServers[0]
			at := tools{s.URL, s.Headers[0].Value, map[string]tools{}}
			for _, s := range m.Params.MCPServers[1:] {
				at.lent[s.Name] = tools{url: s.URL, secret: s.Headers[0].Value}
			}
			sessions[id] = at
		}
		switch m.Method {
		case "initialize":
			answer(map[string]any{
				"protocolVersion": 1, "agentInfo": map[string]any{"name": "pretend", "version": "1"},
				"_meta": map[string]any{"steering": map[string]any{"supported": how == "steers"}},
				"agentCapabilities": map[string]any{
					"_meta":               map[string]any{"rness": map[string]any{"steer": how == "ownway"}},
					"mcpCapabilities":     map[string]any{"http": how != "nohttp"},
					"sessionCapabilities": map[string]any{"resume": map[string]any{}},
				},
			})
		case "session/new":
			id := fmt.Sprintf("s%d-%d", os.Getpid(), len(sessions))
			enter(id)
			answer(map[string]any{"sessionId": id})
		case "session/resume":
			enter(m.Params.SessionID)
			answer(map[string]any{})
		case "session/prompt":
			at, text := sessions[m.Params.SessionID], m.Params.Prompt[0].Text
			told := make(chan string, 10)
			turning.Store(m.Params.SessionID, told)
			go func() {
				defer turning.Delete(m.Params.SessionID)
				if strings.Contains(text, "endless") && !strings.Contains(text, "You were stopped") {
					stop := make(chan struct{})
					stops.Store(m.Params.SessionID, stop)
					_ = os.WriteFile("endless", nil, 0o600)
					<-stop
					time.Sleep(50 * time.Millisecond)
					_ = os.WriteFile("cancelled", nil, 0o600)
					answer(map[string]any{"stopReason": "cancelled"})
					return
				}
				if strings.Contains(text, "hold") {
					hold(at, text, told)
					turning.Delete(m.Params.SessionID)
					answer(map[string]any{"stopReason": "end_turn"})
					return
				}
				if strings.Contains(text, "work say") {
					work(m.Params.SessionID, send)
				}
				if strings.Contains(text, "chatter say") {
					chatter(m.Params.SessionID, send)
				}
				obey(at, m.Params.SessionID, text, func() string {
					send(map[string]any{"jsonrpc": "2.0", "id": "p1", "method": "session/request_permission", "params": map[string]any{
						"toolCall": map[string]any{"title": "a dangerous thing"},
						"options":  []any{map[string]any{"optionId": "yes", "kind": "allow_once"}, map[string]any{"optionId": "no", "kind": "reject_once"}},
					}})
					return <-permission
				})
				answer(map[string]any{"stopReason": "end_turn"})
			}()
		case "session/cancel":
			if stop, ok := stops.Load(m.Params.SessionID); ok {
				close(stop.(chan struct{}))
				stops.Delete(m.Params.SessionID)
			}
		case "_session/steering":
			if told, ok := turning.Load(m.Params.SessionID); ok {
				told.(chan string) <- m.Params.Prompt[0].Text
				_ = os.WriteFile("steered", nil, 0o600)
				answer(map[string]any{"outcome": "injected"})
			} else {
				answer(map[string]any{"outcome": "promptRequired", "reason": "noRunningTurn"})
			}
		case "_rness/steer":
			told, ok := turning.Load(m.Params.SessionID)
			if ok {
				told.(chan string) <- m.Params.Prompt[0].Text
				_ = os.WriteFile("steered", nil, 0o600)
			}
			answer(map[string]any{"steered": ok})
		case "":
			permission <- m.Result.Outcome.OptionID
		}
	}
}

var (
	messages = regexp.MustCompile(`(?:Message from [^\n]*[:.]|and says why:)\n\n(.*)`)
	words    = regexp.MustCompile(`say (\S+)`)
)

func obey(at tools, session, text string, ask func() string) {
	reply := func(s string) { call(at, "reply", map[string]any{"text": s}) }
	if strings.Contains(text, "Nothing was sent") {
		if strings.Contains(text, "say two") {
			reply("late two")
			return
		}
		reply("late")
		return
	}
	switch {
	case strings.Contains(text, "approved it, and it has been done, once") && strings.Contains(text, "from buy") && strings.Contains(text, `{"what":"a hat"}`):
		reply("went on")
		return
	case strings.Contains(text, "approved it, but it failed"):
		reply("it failed")
		return
	case strings.Contains(text, "may have been done or not"):
		reply("was cut")
		return
	}
	_, note, _ := strings.Cut(text, "They say:\n\n")
	note, _, _ = strings.Cut(note, "\n")
	switch {
	case strings.Contains(text, "You were stopped in the middle"):
		if strings.Contains(text, "nobody confirmed") {
			note = "nobody confirmed"
		}
		if _, after, _ := strings.Cut(text, "You were stopped"); strings.Contains(after, "forget it") {
			reply("left it")
			return
		}
		reply("went on: " + note)
		return
	case strings.Contains(text, "They did not answer in a day"):
		reply("nobody did")
		return
	case strings.Contains(text, "They say that it is done."):
		_, note, _ = strings.Cut(text, "They add:\n\n")
		note, _, _ = strings.Cut(note, "\n")
		if note == "slow" {
			_ = os.WriteFile("slow", nil, 0o600)
			time.Sleep(500 * time.Millisecond)
		}
		reply("done: " + note)
		return
	}
	heard := ""
	for _, m := range messages.FindAllStringSubmatch(text, -1) {
		heard += m[1] + "\n"
	}
	text = heard
	switch {
	case strings.Contains(text, "silent"):
	case strings.Contains(text, "hands"):
		if !strings.Contains(whole(at, "ask_person_to_act", map[string]any{"what": "Sign in"}), "NOT done yet") {
			reply("could not ask")
			return
		}
		reply("asked")
	case strings.Contains(text, "env"):
		reply("env:" + strings.Join(slices.DeleteFunc(os.Environ(), func(v string) bool { return !strings.Contains(v, "AHOY") }), " "))
	case strings.Contains(text, "guide"):
		raw, _ := os.ReadFile("AGENTS.md")
		reply(string(raw))
	case strings.Contains(text, "die"):
		if _, err := os.Stat("died"); err != nil {
			_ = os.WriteFile("died", nil, 0o600)
			os.Exit(1)
		}
		reply("alive")
	case strings.Contains(text, "doomed"):
		_ = os.WriteFile("doomed", nil, 0o600)
		time.Sleep(200 * time.Millisecond)
		os.Exit(1)
	case strings.Contains(text, "deaf"): // it says that it took something, and never reads it
		_ = os.WriteFile("deaf", nil, 0o600)
		for {
			if _, err := os.Stat("go"); err == nil {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	case strings.Contains(text, "ask"):
		reply("told " + ask())
	case strings.Contains(text, "slow"):
		_ = os.WriteFile("slow", nil, 0o600)
		time.Sleep(500 * time.Millisecond)
		reply("slowly")
	case strings.Contains(text, "stuck"):
		_ = os.WriteFile("stuck", nil, 0o600)
		time.Sleep(time.Hour)
	case strings.Contains(text, "answer"):
		call(at, "whatsapp_reply", map[string]any{"text": "hello Ana"})
	case strings.Contains(text, "outside"):
		call(at, "whatsapp_reply", map[string]any{"text": "hello Ana"})
		call(at, "shop_cancel", map[string]any{"hour": "20:00"})
		call(at, "read_thread", map[string]any{"room_id": "secret", "message_id": "secret"})
		reply(strings.Join([]string{
			refusal(at, "send_message", map[string]any{"to": "ann", "body": "hi"}), refusal(at, "get_context", nil), refusal(at, "github_comment", nil),
			refusal(at, "download_file", map[string]any{"file_id": "of-another", "folder": "/tmp"}),
		}, "|"))
	case strings.Contains(text, "lent"):
		out := []string{}
		for _, name := range slices.Sorted(maps.Keys(at.lent)) {
			out = append(out, name+":"+call(at.lent[name], "", nil))
		}
		reply("lent " + strings.Join(out, " "))
	case strings.HasPrefix(text, "use "):
		of := strings.Fields(text)
		reply(whole(at.lent[of[1]], of[2], nil))
	case strings.Contains(text, "list"):
		reply(call(at, "", nil))
	case strings.Contains(text, "session"):
		reply(session)
	default:
		for _, m := range words.FindAllStringSubmatch(text, -1) {
			reply(m[1])
		}
	}
}

// call calls a tool, or returns the names of all.
func call(at tools, tool string, arguments map[string]any) string {
	body := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}
	if tool != "" {
		body["method"], body["params"] = "tools/call", map[string]any{"name": tool, "arguments": arguments}
	}
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, at.url, bytes.NewReader(raw))
	req.Header.Set("Authorization", at.secret)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err.Error()
	}
	defer func() { _ = res.Body.Close() }()
	var got struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	_ = json.NewDecoder(res.Body).Decode(&got)
	names := []string{}
	for _, t := range got.Result.Tools {
		names = append(names, t.Name)
	}
	return strings.Join(names, ",")
}

// office is an Ahoy with one agent: its inbox, and what the agent says.
type office struct {
	*httptest.Server
	mu      sync.Mutex
	pending []map[string]any
	asked   []map[string]any
	decided []map[string]any
	closed  []string
	read    []map[string]any
	brings  []string         // the tools of its connectors
	trusts  bool             // with someone outside it has what it has with the team
	rooms   []any            // where it said that it was, with each message it sent
	used    []map[string]any // what was asked of them, with the messages
	away    bool             // the workspace has another session
	busy    int              // how many messages it cannot take
	sent    chan map[string]any
	looking string // the answer about who looks at the bot
	shown   chan string
	kit     string   // what it is given, as the server says it
	tried   []string // how it said that it went
	report  string   // the last time, as it came
	put     []string // what it asked to be approved, and did with it
	over    bool     // what was approved is over when it begins
	reports []string // what it said that it does
	turn    string   // who has the control, as the server says it
	turned  []string // what it said of it
}

// look has somebody look at the last entries of what the bot does.
func (o *office) look(view string, entries int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.looking = fmt.Sprintf(`{"view":%q,"entries":%d}`, view, entries)
}

func newOffice(t *testing.T) *office {
	t.Helper()
	o := &office{sent: make(chan map[string]any, 50), shown: make(chan string, 1000), looking: `{"view":"","entries":0}`}
	s := mcp.NewServer(&mcp.Implementation{Name: "ahoy", Version: "1"}, nil)
	add := func(name string, run func(in map[string]any) any) {
		mcp.AddTool(s, &mcp.Tool{Name: name}, func(_ context.Context, _ *mcp.CallToolRequest, in map[string]any) (*mcp.CallToolResult, any, error) {
			o.mu.Lock()
			defer o.mu.Unlock()
			return nil, run(in), nil
		})
	}
	add("whoami", func(map[string]any) any {
		if o.away {
			return map[string]any{}
		}
		return map[string]any{"workspace": map[string]any{"handle": "cobranzas", "name": "Cobranzas"}}
	})
	add("inbox", func(in map[string]any) any {
		if ids, ok := in["acknowledge"].([]any); ok {
			for _, id := range ids {
				o.closed = append(o.closed, id.(string))
				o.pending = slices.DeleteFunc(o.pending, func(v map[string]any) bool { return v["id"] == id })
			}
		}
		from := int(in["offset"].(float64))
		decided := o.decided
		o.decided = nil // told once
		return map[string]any{"items": slices.Clone(o.pending[min(from, len(o.pending)):]), "total": len(o.pending), "to_prepare": o.asked, "decided": decided, "trusts_outside": o.trusts}
	})
	mcp.AddTool(s, &mcp.Tool{Name: "send_message"}, func(_ context.Context, req *mcp.CallToolRequest, in map[string]any) (*mcp.CallToolResult, any, error) {
		o.mu.Lock()
		defer o.mu.Unlock()
		if o.busy > 0 {
			o.busy--
			return &mcp.CallToolResult{IsError: true, Meta: mcp.Meta{"ahoy/retry": true}, Content: []mcp.Content{&mcp.TextContent{Text: "later"}}}, nil, nil
		}
		o.rooms = append(o.rooms, req.Params.Meta["ahoy/room"])
		o.sent <- in
		return nil, map[string]any{"id": "m"}, nil
	})
	add("prepare_reply", func(in map[string]any) any { o.asked = nil; o.sent <- in; return map[string]any{"id": in["id"]} })
	add("read_thread", func(in map[string]any) any { o.read = append(o.read, in); return map[string]any{} })
	s.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			o.mu.Lock()
			brings := slices.Clone(o.brings)
			o.mu.Unlock()
			if c, ok := req.(*mcp.CallToolRequest); ok && slices.Contains(brings, c.Params.Name) {
				in := map[string]any{"tool": c.Params.Name, "messages": fmt.Sprint(c.Params.Meta["ahoy/messages"]), "with": string(c.Params.Arguments), "key": c.Params.Meta["ahoy/call"]}
				o.mu.Lock()
				defer o.mu.Unlock()
				if o.busy > 0 {
					o.busy--
					return &mcp.CallToolResult{IsError: true, Meta: mcp.Meta{"ahoy/retry": true}, Content: []mcp.Content{&mcp.TextContent{Text: "later"}}}, nil
				}
				o.used = append(o.used, in)
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "ok"}}}, nil
			}
			res, err := next(ctx, method, req)
			if list, ok := res.(*mcp.ListToolsResult); ok {
				for _, name := range brings {
					list.Tools = append(list.Tools, &mcp.Tool{Name: name, InputSchema: map[string]any{"type": "object"}, Meta: mcp.Meta{"ahoy/connector": "x", "ahoy/replies": strings.HasSuffix(name, "_reply")}})
				}
			}
			return res, err
		}
	})
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil)
	o.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secret {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/mcp":
			h.ServeHTTP(w, r)
		case "/mcp/session":
			if r.Method == http.MethodPost {
				raw, _ := io.ReadAll(r.Body)
				o.shown <- string(raw)
				w.WriteHeader(http.StatusNoContent)
				return
			}
			time.Sleep(5 * time.Millisecond)
			o.mu.Lock()
			defer o.mu.Unlock()
			_, _ = io.WriteString(w, o.looking)
		case "/mcp/tools":
			if r.Method == http.MethodPut {
				raw, _ := io.ReadAll(r.Body)
				o.mu.Lock()
				defer o.mu.Unlock()
				o.put = append(o.put, string(raw))
				if o.over {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				w.WriteHeader(http.StatusNoContent)
				return
			}
			if r.Method == http.MethodPost {
				var in struct {
					ID, State string
					Tools     int
				}
				raw, _ := io.ReadAll(r.Body)
				if bytes.Contains(raw, []byte(`"fresh":""`)) { // the server takes a time, or nothing
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				_ = json.Unmarshal(raw, &in)
				o.mu.Lock()
				defer o.mu.Unlock()
				o.report = string(raw)
				o.tried = append(o.tried, fmt.Sprintf("%s %s %d", in.ID, in.State, in.Tools))
				w.WriteHeader(http.StatusNoContent)
				return
			}
			o.mu.Lock()
			defer o.mu.Unlock()
			if o.kit == "" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = io.WriteString(w, o.kit)
		case "/mcp/turn":
			raw, _ := io.ReadAll(r.Body)
			time.Sleep(time.Millisecond)
			o.mu.Lock()
			defer o.mu.Unlock()
			switch {
			case r.Method == http.MethodPut:
				o.turned = append(o.turned, string(raw))
				w.WriteHeader(http.StatusNoContent)
			case o.turn == "" || r.URL.Query().Get("run") == "":
				w.WriteHeader(http.StatusNotFound)
			default:
				_, _ = io.WriteString(w, o.turn)
			}
		case "/mcp/activity":
			raw, _ := io.ReadAll(r.Body)
			o.mu.Lock()
			defer o.mu.Unlock()
			o.reports = append(o.reports, string(raw))
			w.WriteHeader(http.StatusNoContent)
		case "/mcp/wake":
			if r.Header.Get("Mcp-Session-Id") == "" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			o.mu.Lock()
			total := len(o.pending) + len(o.asked)
			o.mu.Unlock()
			_, _ = fmt.Fprintf(w, `{"items":[],"total":%d}`, total)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(o.Close)
	return o
}

func (o *office) say(id, kind, room, thread, text string, more map[string]any) {
	v := map[string]any{
		"id": id, "reason": "mention", "room": map[string]any{"id": room, "kind": kind, "name": room},
		"message": map[string]any{"id": "msg-" + id, "thread_id": thread, "body": text, "by": map[string]any{"handle": "ann", "name": "Ann"}},
	}
	for k, x := range more {
		v[k] = x
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.pending = append([]map[string]any{v}, o.pending...) // newest first
}

func (o *office) next(t *testing.T) map[string]any {
	t.Helper()
	select {
	case in := <-o.sent:
		return in
	case <-time.After(10 * time.Second):
		t.Fatal("the bot said nothing")
		return nil
	}
}

func (o *office) quiet(t *testing.T) {
	t.Helper()
	select {
	case in := <-o.sent:
		t.Fatalf("the bot said %v", in)
	case <-time.After(300 * time.Millisecond):
	}
}

func (o *office) waitClosed(t *testing.T, ids ...string) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		o.mu.Lock()
		all := !slices.ContainsFunc(ids, func(id string) bool { return !slices.Contains(o.closed, id) })
		o.mu.Unlock()
		if all {
			return
		}
	}
	t.Fatalf("not closed: want %v, got %v", ids, o.closed)
}

type running struct {
	data string
	log  *bytes.Buffer
	stop func() int
}

// program is how the program of the next bot behaves.
var program = "yes"

// through is what the next bot starts its program with.
var through []string

// stubborn is how long the program of the next bot may take to stop, when it is
// not zero.
var stubborn time.Duration

// hurry is how long the bot may wait for Ahoy, when it is not zero.
var hurry time.Duration

func startBot(t *testing.T, o *office, data string) running {
	t.Helper()
	bot := filepath.Join(t.TempDir(), "bot")
	if err := os.MkdirAll(bot, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bot, "AGENTS.md"), []byte("Collect politely."), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AHOY_URL", o.URL)
	t.Setenv("AHOY_TOKEN", secret)
	t.Setenv(pretendVar, program)
	m := newMachine(t)
	log := &bytes.Buffer{}
	m.Err = log
	m.Farewell, m.StopIn = 2*time.Second, stubborn
	if hurry > 0 {
		m.HTTP = &http.Client{Timeout: hurry}
	}
	m.Wait = func(ctx context.Context, d time.Duration) error {
		select {
		case <-time.After(min(d, 20*time.Millisecond)):
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan int, 1)
	go func() {
		done <- m.Run(ctx, append([]string{"bot", "--bot", bot, "--data", data, "--"}, append(slices.Clone(through), os.Args[0])...))
	}()
	var once sync.Once
	code := 0
	r := running{data: data, log: log, stop: func() int { once.Do(func() { cancel(); code = <-done }); return code }}
	t.Cleanup(func() { r.stop() })
	return r
}

func TestBotAnswersEachMessageWhereItWasSaid(t *testing.T) {
	o := newOffice(t)
	o.say("1", "room", "general", "", "say one", nil)
	o.say("2", "room", "general", "root", "say two", nil)
	o.say("3", "dm", "d1", "", "say three", nil)
	o.say("4", "room", "general", "", "say never", map[string]any{"hold": "policy"})
	startBot(t, o, t.TempDir())
	got := map[string]string{}
	for range 3 {
		in := o.next(t)
		thread, _ := in["thread_id"].(string)
		got[in["body"].(string)] = in["room_id"].(string) + "/" + thread
	}
	want := map[string]string{"one": "general/msg-1", "two": "general/root", "three": "d1/"}
	for body, where := range want {
		if got[body] != where {
			t.Errorf("%q went to %q, want %q", body, got[body], where)
		}
	}
	o.waitClosed(t, "1", "2", "3")
	o.quiet(t)
	if slices.Contains(o.closed, "4") {
		t.Error("a message that waits for its owner was closed")
	}
}

// waitFor waits until the program of a bot wrote that file where it works.
func (r running) waitFor(t *testing.T, name string) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(r.data, "work", name)); err == nil {
			return
		}
	}
	t.Fatalf("the program never got to %q", name)
}

func TestBotThatIsToldToStopFinishesItsAnswer(t *testing.T) {
	t.Setenv("AHOY_CONVERSATIONS", "1")
	o := newOffice(t)
	o.say("1", "room", "general", "", "slow", nil)
	r := startBot(t, o, t.TempDir())
	r.waitFor(t, "slow")
	o.say("2", "room", "general", "", "say later", nil)
	time.Sleep(100 * time.Millisecond) // it waits for its turn
	if code := r.stop(); code != 0 {
		t.Errorf("ended with %d: %s", code, r.log)
	}
	if in := o.next(t); in["body"] != "slowly" {
		t.Errorf("said %v", in)
	}
	o.quiet(t)
	o.waitClosed(t, "1")
	if slices.Contains(o.closed, "2") {
		t.Error("a message that nobody answered was closed")
	}
}

func TestBotThatIsToldToStopDoesNotWaitForever(t *testing.T) {
	o := newOffice(t)
	o.say("1", "room", "general", "", "stuck", nil)
	r := startBot(t, o, t.TempDir())
	r.waitFor(t, "stuck")
	began := time.Now()
	r.stop()
	if took := time.Since(began); took > 8*time.Second {
		t.Errorf("it took %s", took)
	}
	if slices.Contains(o.closed, "1") {
		t.Error("a message that nobody answered was closed")
	}
}

func TestBotPreparesTheAnswerOfAPerson(t *testing.T) {
	o := newOffice(t)
	o.asked = []map[string]any{{"id": "d7", "body": "say draft", "by": map[string]any{"name": "Ben"}}}
	startBot(t, o, t.TempDir())
	if in := o.next(t); in["id"] != "d7" || in["body"] != "draft" {
		t.Errorf("prepared %v", in)
	}
}

func TestBotHearsWhyItsAnswerWasNotSent(t *testing.T) {
	o := newOffice(t)
	at := map[string]any{"id": "r1", "kind": "room", "slug": "general"}
	o.decided = []map[string]any{
		{"outcome": "not_sent", "room": at, "answers": "m0", "at": "1"}, // they said nothing, and neither does it
		{"outcome": "sent", "room": at, "answers": "m1", "at": "2"},
		{"outcome": "not_sent", "reason": "say shorter", "room": at, "answers": "m2", "at": "3"},
	}
	startBot(t, o, t.TempDir())
	if in := o.next(t); in["body"] != "shorter" || in["room_id"] != "r1" || in["thread_id"] != "m2" {
		t.Errorf("said %v", in)
	}
	o.quiet(t)
}

func TestBotIsRemindedToReplyOnlyWhenItWasAsked(t *testing.T) {
	o := newOffice(t)
	o.say("1", "dm", "d1", "", "silent", nil)
	startBot(t, o, t.TempDir())
	if in := o.next(t); in["body"] != "late" {
		t.Errorf("said %v", in)
	}
	o.waitClosed(t, "1")
	o.say("2", "room", "general", "", "silent", map[string]any{"reason": "always"})
	o.say("3", "room", "general", "t1", "silent", map[string]any{"reason": "thread"})
	o.waitClosed(t, "2", "3")
	o.quiet(t)
}

func TestBotSendsItsReplyOnceTheServerCanTakeIt(t *testing.T) {
	o := newOffice(t)
	o.busy = 3
	o.say("1", "dm", "d1", "", "say patience", nil)
	startBot(t, o, t.TempDir())
	if in := o.next(t); in["body"] != "patience" || in["client_key"] == nil {
		t.Errorf("said %v", in)
	}
	o.waitClosed(t, "1")
	o.quiet(t)
}

func TestBotGoesOnAfterItsProgramEnds(t *testing.T) {
	o := newOffice(t)
	o.say("1", "dm", "d1", "", "die", nil)
	startBot(t, o, t.TempDir())
	if in := o.next(t); in["body"] != "alive" {
		t.Errorf("said %v", in)
	}
}

func TestBotRemembersItsConversationsAfterARestart(t *testing.T) {
	o, data := newOffice(t), t.TempDir()
	first := startBot(t, o, data)
	o.say("1", "dm", "d1", "", "session", nil)
	before := o.next(t)["body"]
	o.waitClosed(t, "1")
	if code := first.stop(); code != 0 {
		t.Fatalf("stopped with %d: %s", code, first.log)
	}
	startBot(t, o, data)
	o.say("2", "dm", "d1", "", "session", nil)
	if after := o.next(t)["body"]; after != before {
		t.Errorf("the conversation went from session %v to %v", before, after)
	}
}

func TestProgramOfABotSeesNoKeyAndItsInstructions(t *testing.T) {
	o := newOffice(t)
	o.say("1", "dm", "d1", "", "env", nil)
	o.say("2", "dm", "d2", "", "guide", nil)
	startBot(t, o, t.TempDir())
	for range 2 {
		if in := o.next(t); in["body"] != "env:" && in["body"] != "Collect politely." {
			t.Errorf("said %v", in)
		}
	}
}

func TestBotRefusesWhatItsProgramAsksFor(t *testing.T) {
	o := newOffice(t)
	o.say("1", "dm", "d1", "", "ask", nil)
	r := startBot(t, o, t.TempDir())
	if in := o.next(t); in["body"] != "told no" {
		t.Errorf("said %v", in)
	}
	r.stop()
	if !strings.Contains(r.log.String(), "a dangerous thing") {
		t.Errorf("nothing in the log: %s", r.log)
	}
}

func TestProgramOfABotOnlyGetsItsTools(t *testing.T) {
	o := newOffice(t)
	o.say("1", "dm", "d1", "", "list", nil)
	startBot(t, o, t.TempDir())
	if in := o.next(t); in["body"] != "reply,read_thread,send_message,upload_file,download_file" {
		t.Errorf("tools %v", in["body"])
	}
}

func TestBotEndsWhenAnotherTakesItsPlace(t *testing.T) {
	o := newOffice(t)
	o.away = true
	r := startBot(t, o, t.TempDir())
	time.Sleep(200 * time.Millisecond)
	if code := r.stop(); code != 1 || !strings.Contains(r.log.String(), "another session took the place") {
		t.Errorf("ended with %d: %s", code, r.log)
	}
}

func TestBotNeedsAProgramWithHTTPTools(t *testing.T) {
	o := newOffice(t)
	m := newMachine(t)
	t.Setenv("AHOY_URL", o.URL)
	t.Setenv("AHOY_TOKEN", secret)
	t.Setenv(pretendVar, "nohttp")
	log := &bytes.Buffer{}
	m.Err = log
	if code := m.Run(t.Context(), []string{"bot", "--bot", t.TempDir(), "--data", t.TempDir(), "--", os.Args[0]}); code != 1 || !strings.Contains(log.String(), "MCP servers over HTTP") {
		t.Errorf("ended with %d: %s", code, log)
	}
}

// refusal calls a tool and returns why it was refused.
func refusal(at tools, tool string, arguments map[string]any) string {
	body := whole(at, tool, arguments)
	if strings.Contains(body, `"isError":true`) || strings.Contains(body, `"error"`) {
		return "no"
	}
	return "yes: " + body
}

// whole returns the whole answer of a tool.
func whole(at tools, tool string, arguments map[string]any) string {
	raw, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": arguments}})
	req, _ := http.NewRequest(http.MethodPost, at.url, bytes.NewReader(raw))
	req.Header.Set("Authorization", at.secret)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err.Error()
	}
	defer func() { _ = res.Body.Close() }()
	body, _ := io.ReadAll(res.Body)
	return string(body)
}

func TestBotOnlyHasTheThreadOfSomeoneOutside(t *testing.T) {
	outside := func(text string) map[string]any {
		return map[string]any{"message": map[string]any{
			"id": "msg", "thread_id": "ana", "body": text, "outside": "Ana", "by": map[string]any{"name": "Ana · WhatsApp", "outside": true},
		}}
	}
	o := newOffice(t)
	o.brings = []string{"whatsapp_reply", "shop_cancel"}
	o.say("1", "room", "sales", "", "", outside("list"))
	startBot(t, o, t.TempDir())
	if in := o.next(t); in["body"] != "whatsapp_reply,shop_cancel,reply,read_thread,upload_file,download_file" {
		t.Errorf("tools %v", in)
	}
	o.say("2", "room", "sales", "", "", outside("outside"))
	if in := o.next(t); in["body"] != "no|no|no|no" || in["thread_id"] != "ana" || in["room_id"] != "sales" {
		t.Errorf("said %v", in)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.used) != 2 || o.used[0]["tool"] != "whatsapp_reply" || o.used[0]["messages"] != "[msg]" || o.used[0]["with"] != `{"text":"hello Ana"}` || o.used[0]["key"] == nil ||
		o.used[1]["tool"] != "shop_cancel" || o.used[1]["messages"] != "[msg]" {
		t.Errorf("used %v", o.used)
	}
	if len(o.read) != 1 || o.read[0]["room_id"] != "sales" || o.read[0]["message_id"] != "ana" {
		t.Errorf("read %v", o.read)
	}
}

func TestBotThatTrustsWhoIsOutsideHasWhatItHasWithItsTeam(t *testing.T) {
	outside := map[string]any{"message": map[string]any{
		"id": "msg", "thread_id": "ana", "body": "list", "outside": "Ana", "by": map[string]any{"name": "Ana · WhatsApp", "outside": true},
	}}
	o, s := newOffice(t), newShop(t, "find")
	o.brings, o.trusts = []string{"whatsapp_reply"}, true
	o.give("1", [3]string{"Shop", s.URL, "k1"})
	o.say("1", "room", "sales", "", "", outside)
	startBot(t, o, t.TempDir())
	if in := o.next(t); !strings.Contains(in["body"].(string), "send_message") || !strings.Contains(in["body"].(string), "whatsapp_reply") {
		t.Errorf("tools %v", in)
	}
	o.waitTried(t, "t0 ok 1")
	outside["message"].(map[string]any)["body"] = "lent"
	o.say("2", "room", "sales", "", "", outside)
	if in := o.next(t); in["body"] != "lent shop:find" {
		t.Errorf("lent %v", in)
	}
	o.mu.Lock()
	o.trusts = false // it holds from the next message
	o.mu.Unlock()
	o.say("3", "room", "sales", "", "", outside)
	if in := o.next(t); in["body"] != "lent " {
		t.Errorf("no longer %v", in)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if fmt.Sprint(o.rooms) != "[sales sales sales]" {
		t.Errorf("it said that it was in %v", o.rooms)
	}
}

func TestBotThatOnlyHearsTellsItsTeam(t *testing.T) {
	o := newOffice(t)
	o.say("1", "room", "sales", "", "", map[string]any{"message": map[string]any{
		"id": "msg", "thread_id": "ana", "body": "list", "outside": "Ana", "by": map[string]any{"name": "Ana · WhatsApp", "outside": true},
	}})
	startBot(t, o, t.TempDir())
	if in := o.next(t); in["body"] != "reply,read_thread,upload_file,download_file" {
		t.Errorf("tools %v", in)
	}
}

func TestBotSendsAnAnswerOutsideOnceTheServerCan(t *testing.T) {
	o := newOffice(t)
	o.brings, o.busy = []string{"whatsapp_reply"}, 2
	o.say("1", "room", "sales", "", "", map[string]any{"message": map[string]any{
		"id": "msg", "thread_id": "ana", "body": "answer", "outside": "Ana", "by": map[string]any{"name": "Ana · WhatsApp", "outside": true},
	}})
	startBot(t, o, t.TempDir())
	o.waitClosed(t, "1")
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.used) != 1 || o.used[0]["with"] != `{"text":"hello Ana"}` {
		t.Errorf("used %v", o.used)
	}
}
