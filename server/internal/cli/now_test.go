package cli_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	second = "0197d3a0-0000-7000-8000-000000000002"
	third  = "0197d3a0-0000-7000-8000-000000000003"
)

// wrote is something the owner wrote to the agent.
type wrote struct {
	message, text, thread string
	now                   bool
}

// talkInAhoy is a server where the owner goes on writing.
type talkInAhoy struct {
	*httptest.Server
	answers chan string // the message and the text
	told    chan string // what the agent is doing

	mu   sync.Mutex
	left []wrote
}

func newTalk(t *testing.T, said ...wrote) *talkInAhoy {
	t.Helper()
	a := &talkInAhoy{answers: make(chan string, 10), told: make(chan string, 100), left: said}
	a.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		switch r.URL.Path {
		case "/mcp/wake":
			a.wake(w, r, raw)
		case "/mcp/answer":
			var got struct{ Item, Text string }
			_ = json.Unmarshal(raw, &got)
			a.answers <- got.Item + " " + got.Text
			w.WriteHeader(http.StatusNoContent)
		case "/mcp/activity":
			a.told <- string(raw)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.Header().Set("Mcp-Session-Id", "s")
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-06-18"}}`)
		}
	}))
	t.Cleanup(a.Close)
	return a
}

// wake gives what does not wait before the rest, as the server does.
func (a *talkInAhoy) wake(w http.ResponseWriter, r *http.Request, raw []byte) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if r.Method == http.MethodPost {
		var done struct{ Items []string }
		_ = json.Unmarshal(raw, &done)
		a.left = slices.DeleteFunc(a.left, func(m wrote) bool { return slices.Contains(done.Items, m.message) })
		w.WriteHeader(http.StatusNoContent)
		return
	}
	out := map[string]any{"items": []string{}, "total": len(a.left)}
	if len(a.left) > 0 {
		m := a.left[max(slices.IndexFunc(a.left, func(m wrote) bool { return m.now }), 0)]
		out["direct"] = map[string]any{"item": m.message, "message": m.message, "text": m.text, "thread": m.thread, "steer": m.now}
	}
	_ = json.NewEncoder(w).Encode(out)
}

func (a *talkInAhoy) writes(m wrote) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.left = append(a.left, m)
}

func (a *talkInAhoy) answer(t *testing.T, message, want string) {
	t.Helper()
	select {
	case got := <-a.answers:
		if got != message+" "+want {
			t.Fatalf("kept %q, want %q for %s", got, want, message)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("no answer to %s", message)
	}
}

func openNow(t *testing.T, a *talkInAhoy, more ...string) (d *rnessDesk, wake string, end func()) {
	t.Helper()
	d = newRnessDesk(t, a.URL)
	d.put(filepath.Join(d.Dir, "settings.json"), on)
	wake = filepath.Join(d.Dir, "chats", "one.wake")
	d.put(filepath.Join(d.Dir, "chats", "one.state"), "working")
	return d, wake, d.open(append([]string{"--wake-file", wake, "--state-file", filepath.Join(d.Dir, "chats", "one.state"), "--direct"}, more...)...)
}

func TestWhatDoesNotWaitJoinsTheTurnAndOneAnswerDoesForBoth(t *testing.T) {
	a := newTalk(t, wrote{message: asked, text: "deploy the web"})
	d, wake, end := openNow(t, a, "--steer")
	defer end()
	d.add(typed("m1", d.takes(wake)), answered("a1", says("On it."), uses("Bash")))

	// One that waits, written before, does not hold it.
	a.writes(wrote{message: third, text: "and the docs"})
	a.writes(wrote{message: second, text: "not on Friday", now: true})
	text := d.takes(wake + ".now")
	if !strings.HasPrefix(text, "[Ahoy message "+second) || !strings.HasSuffix(text, "\n\nnot on Friday") || !strings.Contains(text, "not to wait") {
		t.Fatalf("the session is told: %q", text)
	}
	if _, err := os.Stat(wake); err == nil {
		t.Fatal("the one that waits is in the session")
	}
	d.add(typed("m2", text), answered("a2", says("Left for Monday.")), over("completed"))
	got := []string{<-a.answers, <-a.answers}
	slices.Sort(got)
	if got[0] != asked+" " || got[1] != second+" Left for Monday." {
		t.Fatalf("kept %q", got)
	}

	rest := d.takes(wake)
	if !strings.HasSuffix(rest, "\n\nand the docs") || strings.Contains(rest, "not to wait") {
		t.Fatalf("then the other: %q", rest)
	}
	d.add(typed("m3", rest), answered("a3", says("Those too.")), logged(map[string]any{"id": "end-2", "type": "turn/ended", "outcome": "completed"}))
	a.answer(t, third, "Those too.")
}

func TestWhatJoinsATurnIsAnsweredInItsOwnThread(t *testing.T) {
	a := newTalk(t, wrote{message: asked, text: "deploy the web"})
	d, wake, end := openNow(t, a, "--steer")
	defer end()
	d.add(typed("m1", d.takes(wake)), answered("a1", uses("Bash")))
	a.writes(wrote{message: second, text: "not on Friday", thread: third, now: true})
	d.add(typed("m2", d.takes(wake+".now")), answered("a2", says("Left for Monday.")), over("completed"))
	got := []string{<-a.answers, <-a.answers}
	slices.Sort(got)
	if got[0] != asked+" Left for Monday." || got[1] != second+" Left for Monday." {
		t.Fatalf("each place has its answer: %q", got)
	}
}

func TestWhatWasAnsweredBeforeAnotherJoinedKeepsItsAnswer(t *testing.T) {
	a := newTalk(t, wrote{message: asked, text: "deploy the web"})
	d, wake, end := openNow(t, a, "--steer")
	defer end()
	d.add(typed("m1", d.takes(wake)))
	a.writes(wrote{message: second, text: "and the docs", now: true})
	d.add(answered("a1", says("Deployed.")), typed("m2", d.takes(wake+".now")))
	a.answer(t, asked, "Deployed.")
	d.add(answered("a2", says("Those too.")), over("completed"))
	a.answer(t, second, "Those too.")
}

func TestAnOlderPluginOfRnessGetsItAsAlways(t *testing.T) {
	a := newTalk(t, wrote{message: asked, text: "not on Friday", now: true})
	d, wake, end := openNow(t, a)
	defer end()
	d.add(typed("m1", d.takes(wake)), answered("a1", says("Fine.")), over("completed"))
	a.answer(t, asked, "Fine.")
}

func TestTheOwnerMayOnlyChooseWhatTheProgramCanDo(t *testing.T) {
	for name, tc := range map[string]struct {
		args []string
		want bool
	}{"it can": {[]string{"--steer"}, true}, "it cannot": {nil, false}} {
		t.Run(name, func(t *testing.T) {
			a := newTalk(t)
			m := newWaiter(t, a.URL)
			m.Wait = pause(time.Millisecond)
			if err := os.MkdirAll(filepath.Join(m.Dir, "chats"), 0o700); err != nil {
				t.Fatal(err)
			}
			state := filepath.Join(m.Dir, "chats", "one.state")
			for path, text := range map[string]string{filepath.Join(m.Dir, "settings.json"): on, state: "working"} {
				if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			tell, end := openMCP(t, m, append([]string{"--wake-file", filepath.Join(m.Dir, "chats", "one.wake"), "--state-file", state, "--direct"}, tc.args...)...)
			defer end()
			tell(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
			select {
			case got := <-a.told:
				if strings.Contains(got, `"steers":true`) != tc.want {
					t.Fatalf("told %s", got)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("nothing was told")
			}
		})
	}
}

func TestClaudeCodeTakesItInTheMiddleOfATurn(t *testing.T) {
	a := newTalk(t, wrote{message: asked, text: "deploy the web"})
	d := newClaudeDesk(t, a.URL)
	d.put(filepath.Join(d.Dir, "settings.json"), on)
	defer d.open()()
	d.listens("--steer")
	d.writes(claudeTyped(d.types("in")), claudeUse("t1", "Bash", `{"command":"x"}`))
	a.writes(wrote{message: second, text: "not on Friday", now: true})
	text := d.typesIn("now", "nowsaid", "in")
	if !strings.HasSuffix(text, "\n\nnot on Friday") {
		t.Fatalf("the chat is told: %q", text)
	}
	raw, _ := json.Marshal(text)
	d.writes(`"type":"attachment","attachment":{"type":"queued_command","origin":{"kind":"plugin","name":"ahoy","asUser":true},"prompt":`+string(raw)+`}`,
		claudeAnswer(`{"type":"text","text":"Left for Monday."}`), claudeOver)
	got := []string{<-a.answers, <-a.answers}
	slices.Sort(got)
	if got[0] != asked+" " || got[1] != second+" Left for Monday." {
		t.Fatalf("kept %q", got)
	}
}

func TestAnOlderPluginOfClaudeCodeGetsItWhenItIsFree(t *testing.T) {
	a := newTalk(t, wrote{message: asked, text: "not on Friday", now: true})
	d := newClaudeDesk(t, a.URL)
	d.put(filepath.Join(d.Dir, "settings.json"), on)
	defer d.open()()
	d.listens()
	d.writes(claudeTyped(d.types("in")), claudeAnswer(`{"type":"text","text":"Fine."}`), claudeOver)
	a.answer(t, asked, "Fine.")
}

func TestCodexTakesItInTheTurnThatRuns(t *testing.T) {
	for name, running := range map[string]bool{"in the turn": true, "without one": false} {
		t.Run(name, func(t *testing.T) {
			a := newTalk(t, wrote{message: asked, text: "not on Friday", now: true})
			k := newKeeper(t, a.URL)
			k.starts, k.running = true, running
			defer k.attach()()
			if text := k.takes(); !strings.HasSuffix(text, "\n\nnot on Friday") {
				t.Fatalf("the thread is told: %q", text)
			}
			if k.called("turn/steer") != running || k.called("thread/queue/add") == running {
				t.Fatalf("asked for %v", k.calls)
			}
			k.add(codexAnswer("Left for Monday."), codexLine("event_msg", `{"type":"task_complete","duration_ms":5}`))
			a.answer(t, asked, "Left for Monday.")
		})
	}
}
