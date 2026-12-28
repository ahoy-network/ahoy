package cli_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// gateway is an MCP server that can restart and refuse credentials.
type gateway struct {
	*httptest.Server
	handler atomic.Pointer[mcp.StreamableHTTPHandler]
	secret  atomic.Value // string: the one it takes

	mu    sync.Mutex
	chats map[string]bool // the Ahoy-Session ids heard
	bye   int             // sessions the client ended
	pings int
}

type echo struct {
	Text string `json:"text"`
}

func newGateway(t *testing.T) *gateway {
	t.Helper()
	g := &gateway{chats: map[string]bool{}}
	g.secret.Store(secret)
	g.restart()
	g.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mcp" || r.Header.Get("Authorization") != "Bearer "+g.secret.Load().(string) {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		g.mu.Lock()
		g.chats[r.Header.Get("Ahoy-Session")] = true
		if r.Method == http.MethodDelete {
			g.bye++
		}
		g.mu.Unlock()
		g.handler.Load().ServeHTTP(w, r)
	}))
	t.Cleanup(g.Close)
	return g
}

// restart forgets every session.
func (g *gateway) restart() {
	s := mcp.NewServer(&mcp.Implementation{Name: "ahoy", Version: "1"}, nil)
	s.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if method == "ping" {
				g.mu.Lock()
				g.pings++
				g.mu.Unlock()
			}
			return next(ctx, method, req)
		}
	})
	mcp.AddTool(s, &mcp.Tool{Name: "echo"}, func(_ context.Context, _ *mcp.CallToolRequest, in echo) (*mcp.CallToolResult, echo, error) {
		return nil, in, nil
	})
	g.handler.Store(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil))
}

func (g *gateway) heard() (chats, bye, pings int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.chats), g.bye, g.pings
}

func signIn(t *testing.T, m *machine, server, secret string) {
	t.Helper()
	if err := os.MkdirAll(m.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(m.Dir, "credentials.json"), []byte(`{"server":"`+server+`","secret":"`+secret+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
}

// chat is an agent with `ahoy mcp` started by it.
type chat struct {
	beat chan struct{}
	in   *io.PipeWriter
	out  *io.PipeReader
	done chan int
}

func startMCP(t *testing.T, m *machine) *chat {
	t.Helper()
	c := &chat{beat: make(chan struct{})}
	m.Wait = func(ctx context.Context, d time.Duration) error {
		if d != 30*time.Second { // only the heartbeat goes on
			<-ctx.Done()
			return ctx.Err()
		}
		select {
		case <-c.beat:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	c.start(t, m)
	return c
}

func (c *chat) start(t *testing.T, m *machine) {
	t.Helper()
	c.done = make(chan int, 1)
	var out *io.PipeWriter
	m.In, c.in = io.Pipe()
	c.out, out = io.Pipe()
	m.Out = out
	go func() {
		c.done <- m.Run(t.Context(), []string{"mcp"})
		_ = out.Close()
	}()
}

func (c *chat) connect(ctx context.Context) (*mcp.ClientSession, error) {
	client := mcp.NewClient(&mcp.Implementation{Name: "claude-code", Version: "1"}, nil)
	return client.Connect(ctx, &mcp.IOTransport{Reader: c.out, Writer: c.in}, nil)
}

func say(t *testing.T, s *mcp.ClientSession, text string) (string, bool) {
	t.Helper()
	res, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: "echo", Arguments: echo{text}})
	if err != nil {
		t.Fatal(err)
	}
	return res.Content[0].(*mcp.TextContent).Text, res.IsError
}

func TestMCPCarriesAChatAcrossARestartAndSaysGoodbye(t *testing.T) {
	g, m := newGateway(t), newMachine(t)
	signIn(t, m, g.URL, secret)
	c := startMCP(t, m)
	s, err := c.connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var calls sync.WaitGroup
	for range 8 { // calls do not wait for each other, and none is mixed up
		calls.Go(func() {
			if got, failed := say(t, s, "hi\nthere"); failed || got != `{"text":"hi\nthere"}` {
				t.Errorf("echo: %q %v", got, failed)
			}
		})
	}
	calls.Wait()

	g.restart()
	if got, failed := say(t, s, "again"); failed || got != `{"text":"again"}` {
		t.Fatalf("after a restart: %q %v", got, failed)
	}
	c.beat <- struct{}{}
	c.beat <- struct{}{} // taken once the first has been answered
	if chats, _, pings := g.heard(); chats != 1 || pings == 0 {
		t.Fatalf("%d chats, %d pings", chats, pings)
	}

	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-c.done:
		if code != 0 {
			t.Fatalf("exit %d: %s", code, m.err.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("it outlived the chat")
	}
	if _, bye, _ := g.heard(); bye != 1 {
		t.Fatalf("it said goodbye %d times", bye)
	}
}

func TestMCPTellsTheAgentWhatIsWrongWithTheSignIn(t *testing.T) {
	g, m := newGateway(t), newMachine(t)
	if _, err := startMCP(t, m).connect(t.Context()); err == nil || !strings.Contains(err.Error(), "ahoy login") {
		t.Fatalf("signed out: %v", err)
	}

	m = newMachine(t)
	signIn(t, m, g.URL, secret)
	c := startMCP(t, m)
	s, err := c.connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	g.secret.Store("ahm_tenant_another")
	if got, failed := say(t, s, "x"); !failed || !strings.Contains(got, "ahoy login") || strings.Contains(got, secret) {
		t.Fatalf("revoked: %q %v", got, failed)
	}
	signIn(t, m, g.URL, "ahm_tenant_another")
	if got, failed := say(t, s, "back"); failed || got != `{"text":"back"}` {
		t.Fatalf("after signing in again: %q %v", got, failed)
	}
	g.Close()
	if got, failed := say(t, s, "x"); !failed || !strings.Contains(got, "cannot be reached") {
		t.Fatalf("no server: %q %v", got, failed)
	}
}

func TestMCPAnswersWhatIsNotAMessage(t *testing.T) {
	m := newMachine(t)
	m.In = strings.NewReader("nonsense\n" + `{"jsonrpc":"2.0","id":1,"method":"tools/list"}` + "\n")
	m.Wait = func(ctx context.Context, _ time.Duration) error { <-ctx.Done(); return ctx.Err() }
	lines := strings.Split(strings.TrimSpace(m.run(t, 0, "mcp")), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], "-32600") || !strings.Contains(lines[1], "has not started") {
		t.Fatalf("answers: %q", lines)
	}
}
