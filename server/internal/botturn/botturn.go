// Package botturn is the domain of who has what only one can use: the bot, or the
// person in charge of it. It is a browser, a desktop or a terminal that one of
// its pages shows. Ahoy does not see what happens in it: it only says whose turn
// it is, and the bot stops while it is not its own.
package botturn

import (
	"fmt"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

const (
	// StopIn is how long a bot may take to stop. One that does not answer, such as
	// one from before there were turns, goes on with what it has.
	StopIn = 30 * time.Second
	// AnswerIn is how long what a bot asks for waits. It may make no sense later.
	AnswerIn = 24 * time.Hour
	// keptFor is how long it stays for a bot that is off to hear what became of it.
	keptFor = 7 * 24 * time.Hour
	// MaxWaiting is how many requests of a bot wait at once.
	MaxWaiting = 50

	maxText = 500 // characters, of a note and of what a bot asks for
	maxRun  = 64
)

// State is who has the turn.
type State string

// States of a turn.
const (
	StateBot      State = "bot"
	StateStopping State = "stopping" // the person asked for it, and the bot has not stopped yet
	StateTaken    State = "taken"    // the person has it
)

// End is how the last turn of the person ended.
type End string

// Ends.
const (
	EndNone      End = ""
	EndGiven     End = "given"     // they gave it back
	EndTime      End = "time"      // nobody said that anything was finished
	EndRestarted End = "restarted" // the bot did, and what the person had was lost
	EndUnstopped End = "unstopped" // the bot did not stop, so they never had it
)

// Turn is who has an environment of a bot. All of its pages that are used by
// turns go together, and so do its conversations.
type Turn struct {
	Tenant identity.TenantID
	Bot    identity.WorkspaceID
	Place  int // from 1
	Owner  identity.UserID
	State  State
	// Run is the process of the bot that stopped. Another one has nothing of what
	// the person was using.
	Run string
	// Minutes is how long it lasts once it is taken.
	Minutes int
	// Until is when the state ends by itself; zero for that of the bot.
	Until time.Time
	// Ended and Note say how the last one ended, for the bot to go on.
	Ended    End
	Note     string
	Revision int64 // grows with every change
}

// Now returns the turn as it is at a time, which ends some by itself.
func (t Turn) Now(now time.Time) Turn {
	switch {
	case t.State == StateBot || now.Before(t.Until):
		return t
	case t.State == StateStopping:
		return t.back(EndUnstopped, "")
	}
	return t.back(EndTime, "")
}

func (t Turn) back(how End, note string) Turn {
	t.State, t.Ended, t.Note, t.Run, t.Until = StateBot, how, note, "", time.Time{}
	t.Revision++
	return t
}

// Take asks for the turn. Asking again changes nothing.
func (t Turn) Take(owner identity.UserID, minutes int, now time.Time) Turn {
	if t = t.Now(now); t.State != StateBot {
		return t
	}
	t.State, t.Owner, t.Minutes, t.Until = StateStopping, owner, minutes, now.Add(StopIn)
	t.Ended, t.Note = EndNone, ""
	t.Revision++
	return t
}

// Stopped gives it to the person, once the bot says that it stopped. Saying it
// again changes nothing.
func (t Turn) Stopped(run string, now time.Time) (Turn, error) {
	switch t = t.Now(now); {
	case t.State == StateTaken && t.Run == run:
		return t, nil
	case t.State != StateStopping:
		return t, ErrNotTaken()
	}
	t.State, t.Run, t.Until = StateTaken, run, now.Add(t.length())
	t.Revision++
	return t, nil
}

// Extend makes it last, from now, as long as one that begins.
func (t Turn) Extend(now time.Time) (Turn, error) {
	if t = t.Now(now); t.State != StateTaken {
		return t, ErrNotTaken()
	}
	t.Until = now.Add(t.length())
	t.Revision++
	return t, nil
}

// Give returns it to the bot. It is also how one that was asked for and not
// given yet is called off.
func (t Turn) Give(note string, now time.Time) (Turn, error) {
	if t = t.Now(now); t.State == StateBot {
		return t, ErrNotTaken()
	}
	return t.back(EndGiven, clean(note)), nil
}

// Seen takes that a process of the bot is there. One that is not the one that
// stopped ends the turn.
func (t Turn) Seen(run string, now time.Time) Turn {
	if t = t.Now(now); t.State == StateTaken && t.Run != run {
		return t.back(EndRestarted, "")
	}
	return t
}

// Gone ends the turn of the person, as the bot was turned off or started again.
func (t Turn) Gone(now time.Time) Turn {
	if t = t.Now(now); t.State == StateBot {
		return t
	}
	return t.back(EndRestarted, "")
}

func (t Turn) length() time.Duration { return time.Duration(t.Minutes) * time.Minute }

// ErrNotTaken is for a turn that the person does not have.
func ErrNotTaken() error { return errx.Conflict("it is the turn of the bot now") }

// ErrNoAsk is for a request that is not there: of someone else, over, or from
// too long ago.
func ErrNoAsk() error { return errx.NotFound("this is no longer waiting for anyone") }

// Answer is what became of a request.
type Answer string

// Answers.
const (
	AnswerNone Answer = ""     // the person has not said
	AnswerDone Answer = "done" // they did it, or gave the turn back
	AnswerNot  Answer = "not"  // they will not
	AnswerLate Answer = "late" // they never said; it is not stored
)

// Ask is something a bot needs the person to do with their own hands. Only the
// conversation where it asked waits.
type Ask struct {
	ID        identity.BotAskID
	Tenant    identity.TenantID
	Bot       identity.WorkspaceID
	Place     int
	Owner     identity.UserID // who it is for
	Room      identity.RoomID
	Message   identity.MessageID // the one the bot was answering
	Thread    identity.MessageID // of the conversation, as the bot calls it; zero for none
	Text      string             // what it needs
	Answer    Answer
	Note      string
	CreatedAt time.Time
}

// Over says whether it is from too long ago.
func (a Ask) Over(now time.Time) bool { return !now.Before(a.CreatedAt.Add(AnswerIn)) }

// Waits says whether the person has still to answer.
func (a Ask) Waits(now time.Time) bool { return a.Answer == AnswerNone && !a.Over(now) }

// Now returns the request as it is at a moment: nobody tells when its time is up.
func (a Ask) Now(now time.Time) Ask {
	if a.Answer == AnswerNone && a.Over(now) {
		a.Answer = AnswerLate
	}
	return a
}

// Lost says whether its bot had long enough to go on with it, and never did.
func (a Ask) Lost(now time.Time) bool { return !now.Before(a.CreatedAt.Add(keptFor)) }

// Same says whether another request comes from the same conversation, which has
// one at a time.
func (a Ask) Same(x Ask) bool {
	return a.Bot == x.Bot && a.Place == x.Place && a.Room == x.Room && a.Thread == x.Thread
}

// NewAsk is the input of a bot that needs the person.
type NewAsk struct {
	Room    identity.RoomID
	Message identity.MessageID
	Thread  identity.MessageID
	Text    string
}

// Validate checks the input.
func (n NewAsk) Validate() error {
	if clean(n.Text) == "" {
		return errx.Validation("say what the person has to do").WithDetail("field", "text")
	}
	return short(n.Text, "text")
}

// Ask returns the request.
func (n NewAsk) Ask(t Turn, at time.Time) Ask {
	return Ask{
		ID: identity.NewBotAskID(), Tenant: t.Tenant, Bot: t.Bot, Place: t.Place, Owner: t.Owner,
		Room: n.Room, Message: n.Message, Thread: n.Thread, Text: clean(n.Text), CreatedAt: at,
	}
}

// Reply is what the person says of a request.
type Reply struct {
	Done bool
	Note string // the bot reads it
}

// Validate checks the input.
func (r Reply) Validate() error { return short(r.Note, "note") }

// Answered returns the request with what the person said.
func (a Ask) Answered(r Reply) Ask {
	a.Answer, a.Note = AnswerNot, clean(r.Note)
	if r.Done {
		a.Answer = AnswerDone
	}
	return a
}

// AskView is a request as the person sees it.
type AskView struct {
	Ask
	Name   string // of the bot
	Handle string
}

// Standing is what a bot has to know of its environment.
type Standing struct {
	Turn
	Has       bool  // whether the bot has a page that is used by turns
	BotCanAsk bool  // whether it may ask for the person
	Answers   []Ask // the ones it has to go on with
}

// Mark changes with anything that the bot has to hear of.
func (s Standing) Mark() string {
	mark := fmt.Sprintf("%d.%t.%t", s.Revision, s.Has, s.BotCanAsk)
	for _, a := range s.Answers {
		mark += "." + a.ID.String()
	}
	return mark
}

// Giving is the input to give the turn back.
type Giving struct {
	Note string
}

// Validate checks the input.
func (g Giving) Validate() error { return short(g.Note, "note") }

// Run names a process of a bot, which invents it when it starts.
type Run string

// Validate checks the input.
func (r Run) Validate() error {
	if r == "" || len(r) > maxRun {
		return errx.Validation("say which run of the bot this is").WithDetail("field", "run")
	}
	return nil
}

func short(text, field string) error {
	if len([]rune(text)) > maxText {
		return errx.Validation("it has at most 500 characters").WithDetail("field", field)
	}
	return nil
}

func clean(text string) string { return strings.TrimSpace(strings.ReplaceAll(text, "\x00", "")) }
