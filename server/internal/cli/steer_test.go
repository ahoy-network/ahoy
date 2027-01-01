package cli_test

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// hold is a turn that lasts until there is a file called go. It replies with all
// it was told, and once more with what it missed if its reply is given back.
func hold(at tools, text string, told <-chan string) {
	_ = os.WriteFile("holding", nil, 0o600)
	for {
		if _, err := os.Stat("go"); err == nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	for len(told) > 0 {
		text += <-told
	}
	said := func() string {
		out := []string{}
		for _, w := range []string{"hold", "two", "three"} {
			if strings.Contains(text, w) {
				out = append(out, w)
			}
		}
		return strings.Join(out, "+")
	}
	if back := whole(at, "reply", map[string]any{"text": said()}); strings.Contains(back, "NOT sent yet") {
		text += back
		call(at, "reply", map[string]any{"text": said() + " again"})
	}
}

func (r running) let(t *testing.T) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(r.data, "work", "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

func inDM(o *office, id, text string) { o.say(id, "dm", "d1", "", text, nil) }

func TestBotReadsWhatIsSaidWhileItWorks(t *testing.T) {
	for _, x := range []struct{ name, program, while, first, then string }{
		// It was told in the turn, and may not have read it: it is shown once.
		{"in the turn", "steers", "", "hold+two again", ""},
		// A program that takes nothing in a turn still gets it before it answers.
		{"before it answers", "yes", "", "hold+two again", ""},
		{"in the next turn", "steers", "queue", "hold", "two"},
	} {
		t.Run(x.name, func(t *testing.T) {
			t.Setenv("AHOY_WHILE_WORKING", x.while)
			program = x.program
			t.Cleanup(func() { program = "yes" })
			o := newOffice(t)
			inDM(o, "1", "hold")
			r := startBot(t, o, t.TempDir())
			r.waitFor(t, "holding")
			inDM(o, "2", "say two")
			if x.program == "steers" && x.while == "" {
				r.waitFor(t, "steered")
			} else {
				time.Sleep(300 * time.Millisecond)
			}
			r.let(t)
			if in := o.next(t); in["body"] != x.first {
				t.Errorf("said %v, want %q", in["body"], x.first)
			}
			if x.then != "" {
				if in := o.next(t); in["body"] != x.then {
					t.Errorf("then said %v, want %q", in["body"], x.then)
				}
			}
			o.waitClosed(t, "1", "2")
			o.quiet(t)
		})
	}
}

func TestBotAnswersWhatCameWhileItFailed(t *testing.T) {
	o := newOffice(t)
	inDM(o, "1", "doomed")
	r := startBot(t, o, t.TempDir())
	r.waitFor(t, "doomed")
	inDM(o, "2", "say two")
	if in := o.next(t); !strings.Contains(fmt.Sprint(in["body"]), "I could not work on this") {
		t.Errorf("said %v", in["body"])
	}
	if in := o.next(t); in["body"] != "two" {
		t.Errorf("then said %v", in["body"])
	}
	o.waitClosed(t, "1", "2")
}

func TestBotSaysAgainWhatItsProgramNeverRead(t *testing.T) {
	program = "steers"
	t.Cleanup(func() { program = "yes" })
	o := newOffice(t)
	inDM(o, "1", "deaf")
	r := startBot(t, o, t.TempDir())
	r.waitFor(t, "deaf")
	inDM(o, "2", "say two")
	r.waitFor(t, "steered")
	r.let(t)
	if in := o.next(t); in["body"] != "late two" {
		t.Errorf("said %v", in["body"])
	}
	o.waitClosed(t, "1", "2")
	o.quiet(t)
}

// The translator of the examples is for a program with a way of its own, and the
// manual shows it: it has to work.
func TestTranslatorOfTheExamples(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("there is no node")
	}
	script, err := filepath.Abs("../../../examples/translator/translate.mjs")
	if err != nil {
		t.Fatal(err)
	}
	program, through = "ownway", []string{node, script}
	t.Cleanup(func() { program, through = "yes", nil })
	o := newOffice(t)
	inDM(o, "1", "hold")
	r := startBot(t, o, t.TempDir())
	r.waitFor(t, "holding")
	inDM(o, "2", "say two")
	r.waitFor(t, "steered")
	r.let(t)
	if in := o.next(t); in["body"] != "hold+two again" {
		t.Errorf("said %v", in["body"])
	}
	o.waitClosed(t, "1", "2")
	inDM(o, "3", "say three") // after the turn, as always
	if in := o.next(t); in["body"] != "three" {
		t.Errorf("then said %v", in["body"])
	}
}

func TestBotWaitsForWhoeverWritesInSeveralMessages(t *testing.T) {
	o := newOffice(t)
	part := func(id, text string) {
		o.say(id, "room", "sales", "", "", map[string]any{"message": map[string]any{
			"id": "m" + id, "thread_id": "ana", "body": text, "wait": 1, "by": map[string]any{"name": "Ana", "handle": "ana"},
		}})
	}
	part("1", "say one")
	startBot(t, o, t.TempDir())
	time.Sleep(300 * time.Millisecond)
	part("2", "say two")
	got := fmt.Sprint(o.next(t)["body"], " ", o.next(t)["body"])
	if got != "one two" {
		t.Errorf("said %q", got)
	}
	o.waitClosed(t, "1", "2")
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.reports) == 0 || !strings.Contains(strings.Join(o.reports, " "), `"steers":false`) {
		t.Errorf("reported %v", o.reports)
	}
}

func TestBotRefusesAnotherWayToWork(t *testing.T) {
	t.Setenv("AHOY_WHILE_WORKING", "never")
	m := newMachine(t)
	log := &bytes.Buffer{}
	m.Err = log
	if code := m.Run(t.Context(), []string{"bot", "--bot", t.TempDir(), "--data", t.TempDir(), "--", os.Args[0]}); code == 0 || !strings.Contains(log.String(), "steer or queue") {
		t.Errorf("it said %q", log)
	}
}
