package cli_test

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// newCodex is the background process of Codex, where CODEX_HOME says. It knows
// that thread is idle, and then says each of says. What it is asked goes to the
// channel it returns.
func newCodex(t *testing.T, thread string, says <-chan string) <-chan string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	short, err := os.MkdirTemp("", "cx") // the address of a socket has to be short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(short) })
	socket := filepath.Join(short, "s")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(home, "app-server-control"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(socket, filepath.Join(home, "app-server-control", "app-server-control.sock")); err != nil {
		t.Fatal(err)
	}
	asked := make(chan string, 100)
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.CloseNow() }()
		for {
			_, raw, err := conn.Read(r.Context())
			if err != nil {
				return
			}
			var m struct {
				Method string `json:"method"`
			}
			_ = json.Unmarshal(raw, &m)
			asked <- m.Method
			if m.Method != "thread/read" {
				continue
			}
			if !strings.Contains(string(raw), thread) {
				t.Errorf("asked %s", raw)
			}
			_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"id":2,"result":{"thread":{"id":"`+thread+`","status":{"type":"idle"}}}}`))
			for say := range says {
				if say == "hang up" {
					break
				}
				_ = conn.Write(r.Context(), websocket.MessageText, []byte(say))
			}
			return
		}
	})}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
	return asked
}

func TestMCPTellsWhatTheCodexThreadIsDoing(t *testing.T) {
	const thread, other = "01a2b876-5241-7703-ac4c-274ccfb09440", "01a2b876-5241-7703-ac4c-274ccfb09441"
	told := make(chan string, 100)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/mcp/activity":
			raw, _ := io.ReadAll(r.Body)
			told <- string(raw)
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/mcp" && r.Method == http.MethodPost:
			w.Header().Set("Mcp-Session-Id", "s")
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-06-18"}}`)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(server.Close)
	says := make(chan string)
	asked := newCodex(t, thread, says)
	m := newWaiter(t, server.URL)
	m.Wait = func(ctx context.Context, d time.Duration) error {
		if d >= 30*time.Second {
			<-ctx.Done()
			return ctx.Err()
		}
		return pause(time.Millisecond)(ctx, d)
	}
	expect := func(state string) {
		t.Helper()
		for deadline := time.After(5 * time.Second); ; {
			select {
			case got := <-told:
				if strings.Contains(got, `"`+state+`"`) {
					return
				}
				t.Logf("told %s before %s", got, state)
			case <-deadline:
				t.Fatalf("%s was not told", state)
			}
		}
	}
	status := func(thread, status string) string {
		return `{"method":"thread/status/changed","params":{"threadId":"` + thread + `","status":` + status + `}}`
	}

	tell, end := openMCP(t, m, "--wake-codex", "/bin/codex")
	defer end()
	defer close(says)
	tell(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"codex","version":"1"}}}`)
	time.Sleep(20 * time.Millisecond)
	if len(asked) != 0 {
		t.Fatal("it asked Codex before the chat attached to a workspace")
	}
	tell(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"attach_workspace","arguments":{},"_meta":{"threadId":"` + thread + `"}}}`)
	expect("idle")
	says <- status(thread, `{"type":"active","activeFlags":[]}`)
	expect("working")
	for _, flag := range []string{"waitingOnApproval", "waitingOnUserInput"} {
		says <- `{"method":"another/thing","params":[1]}`
		says <- status(thread, `{"type":"active","activeFlags":["`+flag+`"]}`)
		expect("waiting")
		says <- status(other, `{"type":"systemError"}`)
		says <- status(thread, `{"type":"active","activeFlags":[]}`)
		expect("working")
	}
	says <- status(thread, `{"type":"systemError"}`)
	expect("idle")
	says <- status(thread, `{"type":"active","activeFlags":[]}`)
	expect("working")
	says <- "hang up"
	expect("idle") // it connects again, and asks
	for range 2 {
		for _, want := range []string{"initialize", "initialized", "thread/read"} {
			if got := <-asked; got != want {
				t.Fatalf("asked %q, want %q", got, want)
			}
		}
	}
}
