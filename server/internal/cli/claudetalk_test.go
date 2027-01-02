package cli_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func claudeTyped(text string) string {
	raw, _ := json.Marshal(text)
	return `"type":"user","origin":{"kind":"plugin","name":"ahoy","asUser":true},"message":{"content":` + string(raw) + `}`
}

const claudeOver = `"type":"system","subtype":"turn_duration","durationMs":5`

func openClaude(t *testing.T, a *inAhoy, settings string) (d *claudeDesk, end func()) {
	t.Helper()
	d = newClaudeDesk(t, a.URL)
	d.put(filepath.Join(d.Dir, "settings.json"), settings)
	return d, d.open()
}

func (d *claudeDesk) chat(kind string) string {
	return filepath.Join(d.Dir, "chats", "4242."+kind)
}

// beside is another process that Claude Code starts in the same chat.
func (d *claudeDesk) beside() *machine {
	d.t.Helper()
	m := newWaiter(d.t, d.server)
	m.Dir, m.Home, m.Wait = d.Dir, d.Home, d.Wait
	return m
}

// listens starts the plugin, as Claude Code does with a chat.
func (d *claudeDesk) listens(args ...string) {
	d.t.Helper()
	at := strings.TrimSpace(d.beside().run(d.t, 0, append([]string{"listen"}, args...)...))
	if at != filepath.Join(d.Dir, "chats", "4242") {
		d.t.Fatalf("the plugin is told %q", at)
	}
}

// types does what the plugin does with the text, and returns it.
func (d *claudeDesk) types(said string) string {
	d.t.Helper()
	return d.typesIn("say", "said", said)
}

func (d *claudeDesk) typesIn(from, to, said string) string {
	d.t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if raw, err := os.ReadFile(d.chat(from)); err == nil {
			_ = os.Remove(d.chat(from))
			d.put(d.chat(to), said)
			return string(raw)
		}
	}
	d.t.Fatal("nothing for the chat")
	return ""
}

func TestWhatTheOwnerWritesGoesInTheChatOfClaudeCode(t *testing.T) {
	a := newInAhoy(t, "deploy the web")
	d, end := openClaude(t, a, on)
	defer end()
	d.listens()
	text := d.types("in")
	if !strings.HasPrefix(text, "[Ahoy message "+asked) || !strings.HasSuffix(text, "\n\ndeploy the web") {
		t.Fatalf("the chat is told: %q", text)
	}
	d.writes(claudeTyped(text), claudeUse("t1", "Bash", `{"command":"x"}`), claudeResult("t1", `"content":"","is_error":false`), claudeAnswer(`{"type":"text","text":"Deployed."}`), claudeOver)
	if got := a.answer(t); got != "Deployed." || !a.taken.Load() {
		t.Fatalf("kept %q", got)
	}
}

func TestWhatClaudeCodeRefusesIsANotice(t *testing.T) {
	a := newInAhoy(t, "a private matter")
	d, end := openClaude(t, a, on)
	defer end()
	d.listens()
	d.types("no") // the person stopped a turn, and wrote nothing since
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		if raw, _ := os.ReadFile(d.chat("refused")); strings.TrimSpace(string(raw)) == asked {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("nothing says that it was refused")
		}
	}
	if said := d.beside().run(t, 2, "wait"); !strings.Contains(said, "You have a new message in Ahoy") || strings.Contains(said, "private") {
		t.Fatalf("the notice: %q", said)
	}
	if _, err := os.Stat(d.chat("say")); err == nil || len(a.answers) != 0 {
		t.Fatal("it was given again, or answered")
	}
}

func TestClaudeCodeGetsANoticeWithoutThePlugin(t *testing.T) {
	for name, tc := range map[string]struct {
		settings string
		listens  bool
	}{"an older one": {on, false}, "turned off": {`{"direct":false}`, true}} {
		t.Run(name, func(t *testing.T) {
			a := newInAhoy(t, "a private matter")
			d, end := openClaude(t, a, tc.settings)
			defer end()
			if tc.listens {
				d.listens()
			}
			if said := d.beside().run(t, 2, "wait"); !strings.Contains(said, "You have a new message in Ahoy") || strings.Contains(said, "private") {
				t.Fatalf("the notice: %q", said)
			}
		})
	}
}

func TestAPluginOfClaudeCodeThatIsGoneIsNotWaitedFor(t *testing.T) {
	a := newInAhoy(t, "hi")
	d, end := openClaude(t, a, on)
	defer end()
	d.listens()
	if said := d.beside().run(t, 2, "wait"); !strings.Contains(said, "You have a new message in Ahoy") {
		t.Fatalf("the notice: %q", said)
	}
	if _, err := os.Stat(d.chat("say")); err == nil {
		t.Fatal("the text is still there")
	}
}

func TestClosingClaudeCodeTakesItsNotes(t *testing.T) {
	a := newInAhoy(t, "hi")
	d, end := openClaude(t, a, on)
	d.listens()
	d.writes(claudeTyped(d.types("in")))
	for !a.taken.Load() {
		time.Sleep(time.Millisecond)
	}
	end()
	if got := a.answer(t); !strings.Contains(got, "closed") {
		t.Fatalf("kept %q", got)
	}
	if left, _ := filepath.Glob(d.chat("*")); len(left) != 0 {
		t.Fatalf("it leaves %v", left)
	}
}
