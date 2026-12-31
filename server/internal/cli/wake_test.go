package cli_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const agentPID = 4242

// waker is a server that answers each question about waking with the next of
// says, and then that there is nothing.
type waker struct {
	*httptest.Server
	says  chan string
	asked chan string // the chat of each question
	woken chan string // what was confirmed
}

func newWaker(t *testing.T, says ...string) *waker {
	t.Helper()
	k := &waker{says: make(chan string, len(says)), asked: make(chan string, 100), woken: make(chan string, 100)}
	for _, s := range says {
		k.says <- s
	}
	k.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mcp/wake" || r.Header.Get("Authorization") != "Bearer "+secret {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodPost {
			raw, _ := io.ReadAll(r.Body)
			k.woken <- string(raw)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		select {
		case k.asked <- r.Header.Get("Ahoy-Session"):
		default:
		}
		say := `{"items":[],"total":0}`
		select {
		case say = <-k.says:
		default:
		}
		if say == "down" {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(say))
	}))
	t.Cleanup(k.Close)
	return k
}

func noteChat(t *testing.T, m *machine, value string) {
	t.Helper()
	dir := filepath.Join(m.Dir, "chats")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "4242.chat"), []byte(value+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func newWaiter(t *testing.T, server string) *machine {
	t.Helper()
	t.Setenv("CLAUDE_CODE_ENTRYPOINT", "cli")
	m := newMachine(t)
	m.Parent = func() int { return agentPID }
	signIn(t, m, server, secret)
	return m
}

func TestWaitWakesTheAgentAndConfirms(t *testing.T) {
	k := newWaker(t, `{"items":[],"total":0}`, "down", `{"items":["a","b"],"total":2}`)
	m := newWaiter(t, k.URL)
	looked := 0
	m.Wait = func(ctx context.Context, d time.Duration) error {
		m.waits = append(m.waits, d)
		if looked++; looked == 2 {
			noteChat(t, m, "chat-1") // the agent starts both at once, in any order
		}
		return ctx.Err()
	}
	m.run(t, 2, "wait")
	if said := m.err.String(); m.out.Len() != 0 || !strings.Contains(said, "2 new messages") || strings.Contains(said, secret) {
		t.Fatalf("to the agent: %q, and %q", said, m.out.String())
	}
	if got := <-k.asked; got != "chat-1" {
		t.Fatalf("asked for %q", got)
	}
	var confirmed struct{ Items []string }
	if err := json.Unmarshal([]byte(<-k.woken), &confirmed); err != nil || len(confirmed.Items) != 2 {
		t.Fatalf("confirmed %+v %v", confirmed, err)
	}
	if len(m.waits) != 4 || m.waits[3] <= m.waits[2] {
		t.Fatalf("a server that is down is left alone for longer: %v", m.waits)
	}
}

func TestWaitNotesTheTurnItStarts(t *testing.T) {
	for before, after := range map[string]string{"idle": "working", "waiting": "waiting"} {
		m := newWaiter(t, newWaker(t, `{"items":["a"],"total":1}`).URL)
		noteChat(t, m, "chat-1")
		m.run(t, 0, "state", before)
		m.run(t, 2, "wait")
		if got := readFile(t, filepath.Join(m.Dir, "chats", "4242.state")); got != after+"\n" {
			t.Errorf("%s became %q", before, got)
		}
	}
}

func TestWaitEndsQuietly(t *testing.T) {
	t.Run("with the agent", func(t *testing.T) {
		m := newWaiter(t, newWaker(t).URL)
		noteChat(t, m, "chat-1")
		var parent atomic.Int64
		parent.Store(agentPID)
		m.Parent = func() int { return int(parent.Load()) }
		m.Wait = func(context.Context, time.Duration) error { parent.Store(1); return nil }
		m.run(t, 0, "wait")
	})
	t.Run("when a later one takes over", func(t *testing.T) {
		k := newWaker(t)
		m := newWaiter(t, k.URL)
		noteChat(t, m, "chat-1")
		m.Wait = func(context.Context, time.Duration) error {
			return os.WriteFile(filepath.Join(m.Dir, "chats", "4242.wait"), []byte("another\n"), 0o600)
		}
		m.run(t, 0, "wait")
		if len(k.woken) != 0 || m.err.Len() != 0 {
			t.Fatalf("it woke the agent: %q", m.err.String())
		}
	})
	t.Run("when no chat stays open", func(t *testing.T) {
		k := newWaker(t, `{"items":["a"],"total":1}`)
		m := newWaiter(t, k.URL)
		noteChat(t, m, "chat-1")
		t.Setenv("CLAUDE_CODE_ENTRYPOINT", "sdk-cli")
		m.run(t, 0, "wait")
		if len(k.asked) != 0 || len(k.woken) != 0 || m.err.Len() != 0 {
			t.Fatalf("it waited for a chat that ends by itself: %q", m.err.String())
		}
	})
	t.Run("when it is told to stop", func(t *testing.T) {
		m := newWaiter(t, newWaker(t).URL)
		ctx, stop := context.WithCancel(t.Context())
		m.Wait = func(ctx context.Context, _ time.Duration) error { stop(); return ctx.Err() }
		if code := m.Run(ctx, []string{"wait"}); code != 0 {
			t.Fatalf("exit %d", code)
		}
	})
}

func TestMCPLeavesANoteWhileTheChatIsOpen(t *testing.T) {
	g, m := newGateway(t), newMachine(t)
	m.Parent = func() int { return agentPID }
	signIn(t, m, g.URL, secret)
	c := startMCP(t, m)
	s, err := c.connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(m.Dir, "chats", "4242.chat")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	g.mu.Lock()
	known := g.chats[strings.TrimSpace(string(raw))]
	g.mu.Unlock()
	if !known {
		t.Fatalf("the server does not know the chat %q", raw)
	}
	if info, err := os.Stat(path); err != nil || !windows && info.Mode().Perm() != 0o600 {
		t.Fatalf("others can read it: %v %v", info.Mode(), err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	<-c.done
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("the note outlived the chat: %v", err)
	}
}

// openMCP starts `ahoy mcp` with args. It returns how to say something to it,
// and how to close the chat.
func openMCP(t *testing.T, m *machine, args ...string) (tell func(string), end func()) {
	t.Helper()
	in, out := io.Pipe()
	m.In = in
	done := make(chan int, 1)
	go func() { done <- m.Run(t.Context(), append([]string{"mcp"}, args...)) }()
	tell = func(line string) {
		if _, err := io.WriteString(out, line+"\n"); err != nil {
			t.Error(err)
		}
	}
	return tell, func() {
		_ = out.Close()
		if code := <-done; code != 0 {
			t.Errorf("exit %d", code)
		}
	}
}

// briefly makes the pauses of m short.
func briefly(m *machine) { m.Wait = pause(time.Millisecond) }

// pause waits for d, whatever it is asked to.
func pause(d time.Duration) func(context.Context, time.Duration) error {
	return func(ctx context.Context, _ time.Duration) error {
		select {
		case <-time.After(d):
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func TestMCPWakesByFile(t *testing.T) {
	k := newWaker(t, `{"items":["a"],"total":1}`)
	m := newWaiter(t, k.URL)
	briefly(m)
	path := filepath.Join(m.Dir, "chats", "one.wake")
	_, end := openMCP(t, m, "--wake-file", path)
	defer end()
	var text []byte
	for deadline := time.Now().Add(5 * time.Second); len(text) == 0; {
		if time.Now().After(deadline) {
			t.Fatal("no notice")
		}
		text, _ = os.ReadFile(path)
	}
	if !strings.Contains(string(text), "a new message") {
		t.Fatalf("the notice: %q", text)
	}
	select {
	case <-k.woken:
		t.Fatal("confirmed before the agent took it")
	case <-time.After(50 * time.Millisecond):
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got := <-k.woken; !strings.Contains(got, `"a"`) {
		t.Fatalf("confirmed %q", got)
	}
}

func TestMCPTakesBackANoticeNobodyTook(t *testing.T) {
	k := newWaker(t, `{"items":["a"],"total":1}`)
	m := newWaiter(t, k.URL)
	briefly(m)
	path := filepath.Join(m.Dir, "chats", "one.wake")
	_, end := openMCP(t, m, "--wake-file", path)
	for deadline := time.Now().Add(5 * time.Second); ; {
		if _, err := os.Stat(path); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no notice")
		}
	}
	end()
	if _, err := os.Stat(path); !os.IsNotExist(err) || len(k.woken) != 0 {
		t.Fatalf("left behind: %v, confirmed %d", err, len(k.woken))
	}
}

func TestMCPWakesTheCodexThreadThatAttached(t *testing.T) {
	const thread, other = "01a2b876-5241-7703-ac4c-274ccfb09440", "01a2b876-5241-7703-ac4c-274ccfb09441"
	g := newGateway(t)
	says := make(chan string, 1)
	woken := make(chan string, 1)
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path != "/mcp/wake":
			g.Config.Handler.ServeHTTP(w, r)
		case r.Method == http.MethodPost:
			raw, _ := io.ReadAll(r.Body)
			woken <- string(raw)
			w.WriteHeader(http.StatusNoContent)
		default:
			say := `{"items":[],"total":0}`
			select {
			case say = <-says:
			default:
			}
			_, _ = io.WriteString(w, say)
		}
	}))
	t.Cleanup(front.Close)
	m := newWaiter(t, front.URL)
	briefly(m)
	ran := make(chan []string, 1)
	m.Exec = func(_ context.Context, program string, args ...string) error {
		ran <- append([]string{program}, args...)
		return nil
	}
	tell, end := openMCP(t, m, "--wake-codex", "/bin/codex")
	defer end()
	call := func(tool, thread string) string {
		return `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"` + tool + `","arguments":{},"_meta":{"threadId":"` + thread + `"}}}`
	}
	tell(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"codex","version":"1"}}}`)
	tell(call("attach_workspace", thread))
	tell(call("whoami", other))
	tell(call("attach_workspace", "--config"))
	tell(`{"jsonrpc":"2.0","method":"notifications/initialized"}`) // read once the calls before it are
	says <- `{"items":["a"],"total":1}`
	got := <-ran
	if want := []string{"/bin/codex", "queue", "--thread", thread, "--message"}; !slices.Equal(got[:len(got)-1], want) || !strings.Contains(got[len(got)-1], "a new message") {
		t.Fatalf("ran %q", got)
	}
	if got := <-woken; !strings.Contains(got, `"a"`) {
		t.Fatalf("confirmed %q", got)
	}
}
