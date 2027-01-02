package cli_test

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// keeper is a Codex that keeps what it is given until it is told to start.
type keeper struct {
	*codexDesk
	mu     sync.Mutex
	kept   string // the text
	starts bool   // by itself, as soon as it has something
	busy   bool   // it does not start when it is told to
	cuts   bool   // it hangs up when it gets the first one
	// running says that there is a turn, which takes more.
	running bool
	taken   chan string
	calls   []string
}

func newKeeper(t *testing.T, server string) *keeper {
	t.Helper()
	k := &keeper{codexDesk: newCodexDesk(t, server), taken: make(chan string, 10)}
	k.put(filepath.Join(k.Dir, "settings.json"), on)
	short, err := os.MkdirTemp("", "cx") // the address of a socket has to be short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(short) })
	listener, err := net.Listen("unix", filepath.Join(short, "s"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(k.home, "app-server-control"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(short, "s"), filepath.Join(k.home, "app-server-control", "app-server-control.sock")); err != nil {
		t.Fatal(err)
	}
	daemon := &http.Server{Handler: http.HandlerFunc(k.serve)}
	go func() { _ = daemon.Serve(listener) }()
	t.Cleanup(func() { _ = daemon.Close() })
	k.Exec = func(_ context.Context, _ string, args ...string) error {
		t.Errorf("others can read what a program is started with: %q", args)
		return nil
	}
	return k
}

// start begins a turn with what it kept.
func (k *keeper) start() {
	text, _ := json.Marshal(k.kept)
	k.add(codexItem(`{"type":"UserMessage","id":"u","content":[{"type":"text","text":` + string(text) + `}]}`))
	k.taken <- k.kept
	k.kept = ""
}

func (k *keeper) serve(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer func() { _ = conn.CloseNow() }()
	may := false
	for {
		_, raw, err := conn.Read(r.Context())
		if err != nil {
			return
		}
		var m struct {
			ID     int
			Method string
			Params struct {
				ThreadID           string
				QueuedSubmissionID string
				ExpectedTurnID     string
				Input              []struct{ Type, Text string }
				Capabilities       struct{ ExperimentalAPI bool }
			}
		}
		_ = json.Unmarshal(raw, &m)
		if m.Method == "initialize" {
			may = m.Params.Capabilities.ExperimentalAPI
			continue
		}
		var result any
		k.mu.Lock()
		switch {
		case m.Method == "thread/read":
			result = map[string]any{"thread": map[string]any{"id": codexThread, "status": map[string]string{"type": "idle"}}}
		case m.Method == "thread/turns/list":
			status := map[bool]string{true: "inProgress", false: "completed"}[k.running]
			result = map[string]any{"data": []any{map[string]string{"id": "turn", "status": status}}}
		case m.Method == "turn/steer" && k.running && m.Params.ExpectedTurnID == "turn" && m.Params.ThreadID == codexThread:
			k.kept = m.Params.Input[0].Text
			k.start()
			result = map[string]string{"turnId": "turn"}
		case !strings.HasPrefix(m.Method, "thread/queue/"):
			k.mu.Unlock()
			continue
		case !may || m.Params.ThreadID != codexThread || k.busy && m.Method == "thread/queue/start":
			err = errors.New("no")
		case m.Method == "thread/queue/list":
			data := []any{map[string]any{"id": "mine", "input": []any{map[string]string{"text": "typed by the person"}}}}
			if k.kept != "" {
				data = append(data, map[string]any{"id": "q", "input": []any{map[string]string{"text": k.kept}}})
			}
			result = map[string]any{"data": data, "nextCursor": nil}
		case m.Method == "thread/queue/add":
			if k.kept != "" || len(m.Params.Input) != 1 || m.Params.Input[0].Type != "text" {
				err = errors.New("one text at a time")
				break
			}
			k.kept = m.Params.Input[0].Text
			if k.cuts {
				k.cuts = false
				k.mu.Unlock()
				return // it has it, and nobody hears so
			}
			if k.starts {
				k.start()
			}
			result = map[string]any{"queuedSubmission": map[string]any{"id": "q"}}
		case m.Params.QueuedSubmissionID != "q":
			err = errors.New("another one")
		case m.Method == "thread/queue/start":
			k.start()
			result = map[string]any{"turn": map[string]any{}}
		case m.Method == "thread/queue/delete":
			k.kept = ""
			result = map[string]any{"deleted": true}
		}
		k.calls = append(k.calls, m.Method)
		k.mu.Unlock()
		answer := map[string]any{"id": m.ID, "result": result}
		if err != nil {
			answer = map[string]any{"id": m.ID, "error": map[string]any{"code": -32600, "message": err.Error()}}
		}
		out, _ := json.Marshal(answer)
		_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"method":"another/thing","params":[1]}`))
		_ = conn.Write(r.Context(), websocket.MessageText, out)
	}
}

func (k *keeper) called(method string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, c := range k.calls {
		if c == method {
			return true
		}
	}
	return false
}

func (k *keeper) takes() string {
	k.t.Helper()
	select {
	case text := <-k.taken:
		return text
	case <-time.After(5 * time.Second):
		k.t.Fatal("Codex did not start with it")
		return ""
	}
}

func codexAnswer(text string) string {
	return codexItem(`{"type":"AgentMessage","id":"a","content":[{"type":"Text","text":"` + text + `"}]}`)
}

func TestWhatTheOwnerWritesGoesInTheThreadOfCodex(t *testing.T) {
	a := newInAhoy(t, "/deploy the web")
	k := newKeeper(t, a.URL)
	k.starts = true
	defer k.attach()()
	if text := k.takes(); !strings.HasPrefix(text, "[Ahoy message "+asked) || !strings.HasSuffix(text, "\n\n/deploy the web") {
		t.Fatalf("the thread is told: %q", text)
	}
	k.add(codexAnswer("I will look."), codexCall("c1", `"name":"exec_command","arguments":"{}"`), codexAnswer("Deployed."),
		// how the tool went, said after the answer
		codexLine("response_item", `{"type":"function_call_output","call_id":"c1","output":"x"}`),
		codexLine("event_msg", `{"type":"task_complete","duration_ms":5}`))
	if got := a.answer(t); got != "Deployed." || a.notices.Load() {
		t.Fatalf("kept %q", got)
	}
}

func TestCodexIsToldToStartWithWhatItKeeps(t *testing.T) {
	a := newInAhoy(t, "go on")
	k := newKeeper(t, a.URL)
	defer k.attach()()
	k.takes()
	k.add(codexAnswer("Done."), codexLine("event_msg", `{"type":"task_complete","duration_ms":5}`))
	if got := a.answer(t); got != "Done." {
		t.Fatalf("kept %q", got)
	}
}

func TestCodexIsNotGivenTwiceWhatItKept(t *testing.T) {
	a := newInAhoy(t, "one line\nand \"another\", 100% of it")
	k := newKeeper(t, a.URL)
	k.cuts = true
	defer k.attach()()
	if text := k.takes(); !strings.HasSuffix(text, "\n\none line\nand \"another\", 100% of it") {
		t.Fatalf("the thread is told: %q", text)
	}
	k.add(codexAnswer("Once."), codexLine("event_msg", `{"type":"task_complete","duration_ms":5}`))
	if got := a.answer(t); got != "Once." {
		t.Fatalf("kept %q", got)
	}
	if len(k.taken) != 0 || a.notices.Load() {
		t.Fatal("it was told more than once")
	}
}

func TestWhatCodexDidNotStartWithIsTakenBackWhenItCloses(t *testing.T) {
	a := newInAhoy(t, "go on")
	k := newKeeper(t, a.URL)
	k.busy = true
	end := k.attach()
	for deadline := time.Now().Add(5 * time.Second); !k.called("thread/queue/start"); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("it was not told to start")
		}
	}
	end()
	if !k.called("thread/queue/delete") || k.kept != "" || a.taken.Load() || len(a.answers) != 0 {
		t.Fatalf("it has to come again: %v, confirmed %v", k.calls, a.taken.Load())
	}
}

func TestCodexWithoutItsBackgroundProcessGetsTheNotice(t *testing.T) {
	a := newInAhoy(t, "a private matter")
	d := newCodexDesk(t, a.URL)
	d.put(filepath.Join(d.Dir, "settings.json"), on)
	told := make(chan string, 10)
	d.Exec = func(_ context.Context, _ string, args ...string) error { told <- args[len(args)-1]; return nil }
	defer d.attach()()
	select {
	case text := <-told:
		if !strings.Contains(text, "You have a new message in Ahoy") || strings.Contains(text, "private") {
			t.Fatalf("told %q", text)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("nothing was said")
	}
}
