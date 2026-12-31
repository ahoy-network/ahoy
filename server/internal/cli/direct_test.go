package cli_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const asked = "0197d3a0-0000-7000-8000-000000000001"

// inAhoy is a server where the owner wrote one message to the agent.
type inAhoy struct {
	*httptest.Server
	answers chan string
	taken   atomic.Bool
	fails   atomic.Int32 // how many times keeping an answer fails
	notices atomic.Bool  // somebody asked without wanting what the owner wrote
}

func newInAhoy(t *testing.T, text string) *inAhoy {
	t.Helper()
	a := &inAhoy{answers: make(chan string, 10)}
	a.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		switch {
		case r.URL.Path == "/mcp/wake" && r.Method == http.MethodGet && !a.taken.Load():
			out := map[string]any{"items": []string{"i1"}, "total": 1}
			if r.URL.Query().Has("direct") {
				out["direct"] = map[string]any{"item": "i1", "message": asked, "text": text, "files": []any{map[string]string{"id": "f1", "name": "a.pdf"}}}
			} else {
				a.notices.Store(true)
			}
			_ = json.NewEncoder(w).Encode(out)
		case r.URL.Path == "/mcp/wake" && r.Method == http.MethodPost:
			a.taken.Store(true)
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/mcp/answer":
			if a.fails.Add(-1) >= 0 {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			a.answers <- string(raw)
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/mcp" && r.Method == http.MethodPost:
			w.Header().Set("Mcp-Session-Id", "s")
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-06-18"}}`)
		default:
			_, _ = w.Write([]byte(`{"items":[],"total":0}`))
		}
	}))
	t.Cleanup(a.Close)
	return a
}

func (a *inAhoy) answer(t *testing.T) string {
	t.Helper()
	select {
	case raw := <-a.answers:
		var got struct{ Item, Text string }
		if err := json.Unmarshal([]byte(raw), &got); err != nil || got.Item != "i1" {
			t.Fatalf("answer: %s %v", raw, err)
		}
		return got.Text
	case <-time.After(5 * time.Second):
		t.Fatal("no answer was kept")
		return ""
	}
}

func openDirect(t *testing.T, a *inAhoy, settings string) (d *rnessDesk, wake string, end func()) {
	t.Helper()
	d = newRnessDesk(t, a.URL, said("before", "something of the terminal"))
	d.put(filepath.Join(d.Dir, "settings.json"), settings)
	wake = filepath.Join(d.Dir, "chats", "one.wake")
	d.put(filepath.Join(d.Dir, "chats", "one.state"), "working")
	return d, wake, d.open("--wake-file", wake, "--state-file", filepath.Join(d.Dir, "chats", "one.state"), "--direct")
}

// takes does what the plugin does with the file, and returns the text.
func (d *rnessDesk) takes(wake string) string {
	d.t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if raw, err := os.ReadFile(wake); err == nil {
			d.put(wake+".by", "S1")
			_ = os.Remove(wake)
			return string(raw)
		}
	}
	d.t.Fatal("nothing for the session")
	return ""
}

func logged(event map[string]any) string {
	// rness writes these first, and the reader counts on it.
	start := `{"id":"` + event["id"].(string) + `",` + at + `,"type":"` + event["type"].(string) + `",`
	delete(event, "id")
	delete(event, "type")
	raw, _ := json.Marshal(event)
	return start + string(raw[1:])
}

func typed(id, text string) string {
	return logged(map[string]any{"id": id, "type": "user/message", "intent": "followup", "content": []any{map[string]string{"kind": "text", "text": text}}})
}

func answered(id string, parts ...map[string]any) string {
	return logged(map[string]any{"id": id, "type": "assistant/message", "content": parts})
}

func says(text string) map[string]any { return map[string]any{"kind": "text", "text": text} }

func uses(name string) map[string]any {
	return map[string]any{"kind": "tool_use", "call": "c-" + name, "name": name, "args": map[string]any{}}
}

func over(outcome string) string {
	return logged(map[string]any{"id": "end-" + outcome, "type": "turn/ended", "outcome": outcome})
}

const on = `{"show_sessions":true,"direct":true}`

func TestWhatTheOwnerWritesGoesInTheSessionAndItsAnswerIsKept(t *testing.T) {
	a := newInAhoy(t, "/deploy the web")
	a.fails.Store(1) // it is said again
	d, wake, end := openDirect(t, a, on)
	defer end()
	text := d.takes(wake)
	first, rest, _ := strings.Cut(text, "\n\n")
	if rest != "/deploy the web" || !strings.HasPrefix(first, "[Ahoy message "+asked) || !strings.Contains(first, `"a.pdf" (f1)`) || strings.HasPrefix(text, "/") {
		t.Fatalf("the session is told: %q", text)
	}
	if a.taken.Load() {
		t.Fatal("confirmed before it was in the session")
	}
	d.add(answered("old", says("of another turn")), strings.Replace(over("completed"), "end-", "earlier-", 1), typed("m1", text), answered("a1", says("I will look."), uses("Bash")))
	d.add(answered("a2", says("Deployed.")), over("completed"))
	if got := a.answer(t); got != "Deployed." {
		t.Fatalf("kept %q", got)
	}
	if !a.taken.Load() || a.notices.Load() {
		t.Fatal("it is confirmed, and there is no notice besides")
	}
}

func TestATurnWithoutAnAnswerSaysSo(t *testing.T) {
	long := strings.Repeat("ñ", 16001)
	for name, tc := range map[string]struct {
		lines []string
		want  string
	}{
		"stopped":   {[]string{answered("a1", says("half"), uses("Bash")), over("cancelled")}, "I was stopped before I answered."},
		"failed":    {[]string{logged(map[string]any{"id": "x", "type": "assistant/attempt", "outcome": map[string]string{"kind": "error", "message": "no credit"}}), over("failed")}, "Something went wrong before I could answer: no credit"},
		"nothing":   {[]string{answered("a1", says("I will look."), uses("Bash")), over("completed")}, "I finished without anything to say."},
		"by a file": {[]string{answered("a1", uses("mcp__ahoy__send_message")), over("completed")}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			a := newInAhoy(t, "hi")
			d, wake, end := openDirect(t, a, on)
			defer end()
			d.add(append([]string{typed("m1", d.takes(wake))}, tc.lines...)...)
			if got := a.answer(t); got != tc.want {
				t.Fatalf("kept %q", got)
			}
		})
	}
	t.Run("too long", func(t *testing.T) {
		a := newInAhoy(t, "hi")
		d, wake, end := openDirect(t, a, on)
		defer end()
		d.add(typed("m1", d.takes(wake)), answered("a1", says(long)), over("completed"))
		if got := a.answer(t); len([]rune(got)) != 16000 || !strings.HasSuffix(got, "The rest is in the session.") {
			t.Fatalf("kept %d characters", len([]rune(got)))
		}
	})
	t.Run("closed", func(t *testing.T) {
		a := newInAhoy(t, "hi")
		d, wake, end := openDirect(t, a, on)
		d.add(typed("m1", d.takes(wake)), answered("a1", says("half")))
		for !a.taken.Load() {
			time.Sleep(time.Millisecond)
		}
		end()
		if got := a.answer(t); got != "The session was closed before I could answer." {
			t.Fatalf("kept %q", got)
		}
	})
}

func TestWhatTheSessionTookIsNeverGivenAgain(t *testing.T) {
	a := newInAhoy(t, "send the invoices")
	d, wake, end := openDirect(t, a, on)
	defer end()
	d.takes(wake)
	_ = os.Remove(d.log) // it keeps its sessions somewhere else
	d.put(filepath.Join(d.Dir, "chats", "one.state"), "idle")
	if got := a.answer(t); !strings.Contains(got, "could not be read") || !a.taken.Load() {
		t.Fatalf("kept %q", got)
	}
	time.Sleep(50 * time.Millisecond)
	if _, err := os.Stat(wake); err == nil {
		t.Fatal("it was given twice")
	}
}

func TestWhatTheOwnerWritesIsANoticeUnlessTheyTurnedItOn(t *testing.T) {
	for _, settings := range []string{`{"show_sessions":true}`, `{"show_sessions":true,"direct":false}`} {
		a := newInAhoy(t, "a private matter")
		d, wake, end := openDirect(t, a, settings)
		if text := d.takes(wake); !strings.Contains(text, "You have a new message in Ahoy") || strings.Contains(text, "private") {
			t.Errorf("%s: %q", settings, text)
		}
		end()
		if _, err := os.Stat(wake + ".by"); err == nil {
			t.Error("it left a file behind")
		}
	}
}

func TestSetupTurnsDirectOnAndKeepsTheChoice(t *testing.T) {
	m, _ := newDesk(t, "rness")
	kept := func() string { return readFile(t, filepath.Join(m.Dir, "settings.json")) }
	if err := os.MkdirAll(m.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	// As a version without it left them.
	if err := os.WriteFile(filepath.Join(m.Dir, "settings.json"), []byte(`{"show_sessions":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct{ flag, want, says string }{
		{"--yes", "true", "straight into its session"}, {"--no-direct", "false", "as a notice"}, {"--yes", "false", "as a notice"}, {"--direct", "true", "straight into its session"},
	} {
		said := m.run(t, 0, "setup", "--yes", step.flag)
		if !strings.Contains(kept(), `"direct": `+step.want) || !strings.Contains(kept(), `"show_sessions": false`) || !strings.Contains(said, step.says) {
			t.Errorf("after %s it keeps %s and said %s", step.flag, kept(), said)
		}
	}
	m.run(t, 2, "setup", "--direct", "--no-direct")
}
