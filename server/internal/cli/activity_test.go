package cli_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStateLeavesANoteAndSaysNothing(t *testing.T) {
	m := newMachine(t)
	m.Parent = func() int { return agentPID }
	if said := m.run(t, 0, "state", "waiting"); said != "" {
		t.Fatalf("it said %q", said)
	}
	if got := readFile(t, filepath.Join(m.Dir, "chats", "4242.state")); got != "waiting\n" {
		t.Fatalf("noted %q", got)
	}
	// Claude Code would take 2 as an order to stop the agent.
	for _, args := range [][]string{{"state"}, {"state", "asleep"}, {"state", "idle", "idle"}} {
		m.run(t, 1, args...)
	}
}

func TestMCPTellsWhatTheAgentIsDoing(t *testing.T) {
	told := make(chan string, 100)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/mcp/activity" && r.Header.Get("Ahoy-Session") != "":
			raw, _ := io.ReadAll(r.Body)
			told <- r.Method + " " + string(raw)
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
	expect := func(state string) {
		t.Helper()
		select {
		case got := <-told:
			if !strings.HasPrefix(got, "POST ") || !strings.Contains(got, `"`+state+`"`) {
				t.Fatalf("told %q, want %s", got, state)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s was not told", state)
		}
	}
	for _, own := range []bool{false, true} {
		m := newWaiter(t, server.URL)
		// Long enough for nothing to be told again by the passing of time alone.
		m.Wait = pause(20 * time.Millisecond)
		path, args := filepath.Join(m.Dir, "chats", "4242.state"), []string(nil)
		if own {
			path = filepath.Join(m.Dir, "chats", "one.state")
			args = []string{"--state-file", path}
		}
		write := func(state string) {
			t.Helper()
			if err := os.WriteFile(path, []byte(state), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		tell, end := openMCP(t, m, args...)
		tell(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
		for _, state := range []string{"working", "waiting", "idle"} {
			write(state)
			expect(state)
		}
		write("nonsense")
		tell(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"inbox"}}`)
		write("idle")
		select {
		case got := <-told:
			t.Fatalf("told %q, which it had", got)
		case <-time.After(100 * time.Millisecond):
		}
		tell(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"attach_workspace"}}`)
		expect("idle")
		end()
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("the note outlived the chat: %v", err)
		}
	}
}

func TestMCPTellsAgainWhatTheServerDidNotHear(t *testing.T) {
	for name, c := range map[string]struct {
		status int
		again  bool
	}{
		"it is down":            {http.StatusBadGateway, true},
		"it does not know this": {http.StatusNotFound, false},
	} {
		t.Run(name, func(t *testing.T) {
			told := make(chan struct{}, 100)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/mcp/activity" {
					told <- struct{}{}
					w.WriteHeader(c.status)
					return
				}
				w.Header().Set("Mcp-Session-Id", "s")
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-06-18"}}`)
			}))
			t.Cleanup(server.Close)
			m := newWaiter(t, server.URL)
			looks := make(chan struct{})
			m.Wait = func(ctx context.Context, d time.Duration) error {
				if d != time.Second {
					<-ctx.Done()
					return ctx.Err()
				}
				select {
				case <-looks:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			tell, end := openMCP(t, m)
			defer end()
			tell(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
			if err := os.WriteFile(filepath.Join(m.Dir, "chats", "4242.state"), []byte("idle"), 0o600); err != nil {
				t.Fatal(err)
			}
			for deadline := time.Now().Add(5 * time.Second); len(told) == 0; {
				if time.Now().After(deadline) {
					t.Fatal("it was not told")
				}
				looks <- struct{}{}
			}
			for range 20 {
				looks <- struct{}{}
			}
			if again := len(told) > 1; again != c.again {
				t.Fatalf("told %d times in 20 seconds", len(told))
			}
		})
	}
}
