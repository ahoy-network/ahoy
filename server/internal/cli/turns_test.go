package cli_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// turnIs is what the server says of who has the control.
func (o *office) turnIs(mark, state, ended, note, answers string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.turn = fmt.Sprintf(`{"mark":%q,"has":true,"bot_can_ask":true,"state":%q,"ended":%q,"note":%q,"answers":[%s]}`, mark, state, ended, note, answers)
}

func (o *office) waitTurn(t *testing.T, want string) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		o.mu.Lock()
		all := slices.Clone(o.turned)
		o.mu.Unlock()
		if slices.ContainsFunc(all, func(s string) bool { return strings.Contains(s, want) }) {
			return
		}
	}
	t.Fatalf("it never said %s: %v", want, o.turned)
}

func (r running) wrote(name string) bool {
	_, err := os.Stat(filepath.Join(r.data, "work", name))
	return err == nil
}

func TestBotStopsWhileItsPersonHasTheControl(t *testing.T) {
	o := newOffice(t)
	o.turnIs("1", "bot", "", "", "")
	inDM(o, "1", "endless")
	r := startBot(t, o, t.TempDir())
	r.waitFor(t, "endless")
	o.turnIs("2", "stopping", "", "", "")
	o.waitTurn(t, `"do":"stopped"`)
	if !r.wrote("cancelled") {
		t.Fatal("it said that it stopped before its program did")
	}
	o.turnIs("3", "taken", "", "", "")
	o.say("2", "dm", "d2", "", "say two", nil)
	o.quiet(t)
	o.turnIs("4", "bot", "given", "I signed in", "")
	said := []string{}
	for range 2 {
		in := o.next(t)
		said = append(said, in["room_id"].(string)+" "+in["body"].(string))
	}
	slices.Sort(said)
	// The one that was stopped goes on in its session, and hears of it.
	if want := []string{"d1 went on: I signed in", "d2 two"}; !slices.Equal(said, want) {
		t.Errorf("said %q, want %q", said, want)
	}
	o.waitClosed(t, "1", "2")
	o.quiet(t)
}

// What is said in the conversation that was stopped is read before it goes on.
func TestBotReadsWhatItsPersonSaysWithTheControl(t *testing.T) {
	o := newOffice(t)
	o.turnIs("1", "bot", "", "", "")
	inDM(o, "1", "endless")
	r := startBot(t, o, t.TempDir())
	r.waitFor(t, "endless")
	o.turnIs("2", "stopping", "", "", "")
	o.waitTurn(t, `"do":"stopped"`)
	inDM(o, "2", "forget it")
	o.quiet(t)
	o.turnIs("3", "bot", "given", "", "")
	if in := o.next(t); in["body"] != "left it" {
		t.Errorf("said %v", in["body"])
	}
	o.waitClosed(t, "1", "2")
	o.quiet(t)
}

func TestBotStartsWhileItsPersonHasTheControl(t *testing.T) {
	o := newOffice(t)
	o.turnIs("1", "taken", "", "", "")
	r := startBot(t, o, t.TempDir())
	time.Sleep(200 * time.Millisecond)
	inDM(o, "1", "say one")
	o.quiet(t)
	// Told to stop meanwhile, it leaves the message for the next one.
	if code := r.stop(); code != 0 {
		t.Errorf("it ended with %d: %s", code, r.log)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.closed) != 0 {
		t.Errorf("it closed %v", o.closed)
	}
}

func TestBotEndsAProgramThatDoesNotStop(t *testing.T) {
	stubborn = 300 * time.Millisecond
	t.Cleanup(func() { stubborn = 0 })
	o := newOffice(t)
	o.turnIs("1", "bot", "", "", "")
	inDM(o, "1", "stuck")
	r := startBot(t, o, t.TempDir())
	r.waitFor(t, "stuck")
	o.turnIs("2", "stopping", "", "", "")
	o.waitTurn(t, `"do":"stopped"`)
	o.turnIs("3", "bot", "time", "", "")
	if in := o.next(t); in["body"] != "went on: nobody confirmed" {
		t.Errorf("said %v", in["body"])
	}
}

func TestBotAsksItsPersonToDoSomething(t *testing.T) {
	o := newOffice(t)
	o.turnIs("1", "bot", "", "", "")
	inDM(o, "1", "hands")
	startBot(t, o, t.TempDir())
	if in := o.next(t); in["body"] != "asked" {
		t.Errorf("said %v", in["body"])
	}
	o.waitTurn(t, `"text":"Sign in"`)
	o.waitTurn(t, `"message_id":"msg-1"`)
	o.turnIs("2", "bot", "", "", `{"id":"a1","room_id":"d1","message_id":"msg-1","text":"Sign in","answer":"done","note":"The code was 1"}`)
	if in := o.next(t); in["body"] != "done: The code was 1" || in["room_id"] != "d1" {
		t.Errorf("said %v", in)
	}
	o.waitTurn(t, `"do":"heard"`)
	o.quiet(t)
}

// Told to stop while it goes on with an answer, it finishes, as with any message.
func TestBotFinishesWhatItsPersonAnswered(t *testing.T) {
	o := newOffice(t)
	o.turnIs("1", "bot", "", "", `{"id":"a1","room_id":"d1","message_id":"msg-1","text":"Sign in","answer":"done","note":"slow"}`)
	r := startBot(t, o, t.TempDir())
	r.waitFor(t, "slow")
	if code := r.stop(); code != 0 {
		t.Errorf("it ended with %d: %s", code, r.log)
	}
	if in := o.next(t); in["body"] != "done: slow" {
		t.Errorf("said %v", in["body"])
	}
	o.waitTurn(t, `"do":"heard"`)
}

func TestBotGoesOnWithoutAnAnswer(t *testing.T) {
	o := newOffice(t)
	o.turnIs("1", "bot", "", "", `{"id":"a1","room_id":"d1","message_id":"msg-1","text":"Sign in","answer":"late"}`)
	startBot(t, o, t.TempDir())
	if in := o.next(t); in["body"] != "nobody did" {
		t.Errorf("said %v", in["body"])
	}
	o.waitTurn(t, `"do":"heard"`)
}

func TestBotOnlyAsksWhereItMay(t *testing.T) {
	for name, c := range map[string]struct {
		turn string
		more map[string]any
		want bool
	}{
		"it may":            {turn: `{"mark":"1","has":true,"bot_can_ask":true,"state":"bot"}`, want: true},
		"it was turned off": {turn: `{"mark":"1","has":true,"bot_can_ask":false,"state":"bot"}`},
		"it has no turns":   {turn: `{"mark":"1","has":false,"bot_can_ask":false,"state":"bot"}`},
		"an earlier server": {},
	} {
		t.Run(name, func(t *testing.T) {
			o := newOffice(t)
			o.turn = c.turn
			inDM(o, "1", "list")
			startBot(t, o, t.TempDir())
			if in := o.next(t); strings.Contains(in["body"].(string), "ask_person_to_act") != c.want {
				t.Errorf("it has %v", in["body"])
			}
		})
	}
}
