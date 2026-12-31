// Package sessionview is the domain of a person looking at the session of an
// agent of theirs: what was said in the agent's own program, as it goes. The
// program reads it on the person's machine, or is the one of a bot, and sends it
// only while somebody is looking. It passes through memory: nothing here is
// stored, published or logged, and only the owner of the agent gets it.
package sessionview

import (
	"slices"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Limits.
const (
	DefaultEntries = 100
	MaxEntries     = 1000
	MaxText        = 64 << 10 // bytes of one text
	maxLabel       = 300      // bytes of an id, a name or a title
)

// Status says whether the program can show the session.
type Status string

// Statuses.
const (
	StatusShown       Status = "shown"
	StatusOff         Status = "off"         // its person did not allow it on that machine
	StatusUnsupported Status = "unsupported" // the program has no way to read that agent's sessions
	StatusUnreadable  Status = "unreadable"  // it should, but the session could not be read
)

func (s Status) valid() bool {
	switch s {
	case StatusShown, StatusOff, StatusUnsupported, StatusUnreadable:
		return true
	}
	return false
}

// Kind is what an entry of a session is.
type Kind string

// Kinds.
const (
	KindSaid   Kind = "said"   // the person, in the program
	KindAnswer Kind = "answer" // the agent
	KindTool   Kind = "tool"   // the agent used a tool
	KindWoken  Kind = "woken"  // a message in Ahoy started the turn
	KindNote   Kind = "note"   // the program told the agent something, such as a job that ended
	KindEnd    Kind = "end"    // of a turn

	// Only of a bot.
	KindThought Kind = "thought"
	KindReply   Kind = "reply" // what it said in Ahoy; an answer is only in its program
)

func (k Kind) valid() bool {
	switch k {
	case KindSaid, KindAnswer, KindTool, KindWoken, KindNote, KindEnd, KindThought, KindReply:
		return true
	}
	return false
}

// State is how a tool or a turn went.
type State string

// States.
const (
	StateNone    State = ""
	StateRunning State = "running"
	StateDone    State = "done"
	StateFailed  State = "failed"
	StateStopped State = "stopped" // by the person, or with its turn
)

func (s State) valid() bool {
	switch s {
	case StateNone, StateRunning, StateDone, StateFailed, StateStopped:
		return true
	}
	return false
}

// Entry is one line of a session. One with the id of an earlier one replaces it.
type Entry struct {
	ID     string    `json:"id"`
	Kind   Kind      `json:"kind"`
	At     time.Time `json:"at"`
	Text   string    `json:"text,omitempty"` // of a tool, its title
	Cut    bool      `json:"cut,omitempty"`  // the text goes on in the program
	Images int       `json:"images,omitempty"`
	Tool   string    `json:"tool,omitempty"`
	State  State     `json:"state,omitempty"`
	Millis int64     `json:"ms,omitempty"` // how long it took
	// Message is the one of Ahoy that the text is, which its owner wrote there.
	Message string `json:"message,omitempty"`

	// Only of a bot.
	Talk   string `json:"talk,omitempty"`   // the id of its Talk
	By     string `json:"by,omitempty"`     // who said it
	Input  string `json:"input,omitempty"`  // what a tool was given
	Output string `json:"output,omitempty"` // and what it returned
}

func (e Entry) valid() bool {
	return e.ID != "" && len(e.ID) <= maxLabel && len(e.Tool) <= maxLabel && len(e.Text) <= MaxText &&
		len(e.Message) <= maxLabel && len(e.Talk) <= maxLabel && len(e.By) <= maxLabel && len(e.Input) <= MaxText && len(e.Output) <= MaxText &&
		e.Kind.valid() && e.State.valid()
}

// ofBot reports whether the entry has what only a bot may send.
func (e Entry) ofBot() bool {
	return e.Kind == KindThought || e.Kind == KindReply || e.Talk != "" || e.By != "" || e.Input != "" || e.Output != ""
}

// Talk is one of the conversations that a bot takes part in at the same time.
// One with the id of an earlier one replaces it.
type Talk struct {
	ID     string    `json:"id"`
	Title  string    `json:"title"`
	Room   string    `json:"room,omitempty"` // empty for a draft
	Thread string    `json:"thread,omitempty"`
	State  TalkState `json:"state,omitempty"`
	Since  time.Time `json:"since"` // of its state
}

func (t Talk) valid() bool {
	return t.ID != "" && len(t.ID) <= maxLabel && len(t.Title) <= maxLabel && len(t.Room) <= maxLabel && len(t.Thread) <= maxLabel && t.State.valid()
}

// TalkState is what a bot does in a conversation.
type TalkState string

// States of a conversation.
const (
	TalkIdle    TalkState = ""
	TalkQueued  TalkState = "queued" // until it ends with another
	TalkWorking TalkState = "working"
)

func (s TalkState) valid() bool {
	switch s {
	case TalkIdle, TalkQueued, TalkWorking:
		return true
	}
	return false
}

// Activity is what an agent does between two entries.
type Activity string

// Activities.
const (
	ActivityNone       Activity = ""
	ActivityThinking   Activity = "thinking"
	ActivityWriting    Activity = "writing"
	ActivityCompacting Activity = "compacting" // summing up the conversation to go on
)

func (a Activity) valid() bool {
	switch a {
	case ActivityNone, ActivityThinking, ActivityWriting, ActivityCompacting:
		return true
	}
	return false
}

// Doing is what the agent does at the moment.
type Doing struct {
	What  Activity   `json:"what"`
	Text  string     `json:"text,omitempty"` // the answer it is writing, so far
	Since *time.Time `json:"since,omitempty"`
}

// Update is what changed in a session since the one before.
type Update struct {
	View    identity.SessionViewID `json:"view"`
	Status  Status                 `json:"status"`
	Reset   bool                   `json:"reset,omitempty"` // forget what came before
	Title   string                 `json:"title,omitempty"`
	More    bool                   `json:"more,omitempty"` // the session has entries before the first
	Entries []Entry                `json:"entries,omitempty"`
	Doing   Doing                  `json:"doing"`
	Talks   []Talk                 `json:"talks,omitempty"` // of a bot, those that changed
	// Place is the environment of a bot that sends it, each with entries of its
	// own. The server says it, not the program.
	Place int `json:"place,omitempty"`
}

// Validate checks what a program sent.
func (u Update) Validate() error {
	if u.View.IsZero() || !u.Status.valid() || len(u.Title) > maxLabel || len(u.Entries) > MaxEntries || len(u.Talks) > MaxEntries ||
		!u.Doing.What.valid() || len(u.Doing.Text) > MaxText {
		return errx.Validation("this is not an update of a session")
	}
	for _, e := range u.Entries {
		if !e.valid() {
			return errx.Validation("an entry of the session is not valid")
		}
	}
	for _, t := range u.Talks {
		if !t.valid() {
			return errx.Validation("a conversation of the session is not valid")
		}
	}
	return nil
}

// OfBot reports whether the update has what only a bot may send: what an agent
// thinks, and what its tools ran and returned, never leave a person's machine.
func (u Update) OfBot() bool {
	return len(u.Talks) > 0 || slices.ContainsFunc(u.Entries, Entry.ofBot)
}

// size is about how much memory the update takes.
func (u Update) size() int {
	n := 200 + len(u.Doing.Text) + 400*len(u.Talks)
	for _, e := range u.Entries {
		n += 200 + len(e.Text) + len(e.Input) + len(e.Output)
	}
	return n
}

// Backlog is what somebody looking has not been sent yet.
type Backlog struct {
	updates []Update
	size    int
}

// maxBacklog is how far behind a slow connection may be.
const maxBacklog = 16 << 20

// Add reports false when there is too much waiting already. A reset takes the
// place of all that was waiting of the same environment.
func (b *Backlog) Add(u Update) bool {
	if u.Reset {
		b.updates = slices.DeleteFunc(b.updates, func(had Update) bool { return had.Place == u.Place })
		b.size = 0
		for _, left := range b.updates {
			b.size += left.size()
		}
	}
	b.size += u.size()
	b.updates = append(b.updates, u)
	return b.size <= maxBacklog
}

// Take empties the backlog.
func (b *Backlog) Take() []Update {
	out := b.updates
	*b = Backlog{}
	return out
}

// Wanted is what the program of an agent has to send. A zero View is nothing:
// nobody is looking.
type Wanted struct {
	View    identity.SessionViewID
	Entries int // the latest ones to start with
}
