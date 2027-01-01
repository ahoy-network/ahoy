package bottool

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

const (
	// DecideIn is how long a request lasts, decided or not. What it asks for may
	// make no sense later.
	DecideIn = 24 * time.Hour
	// MaxWaiting is how many requests of a bot wait at once.
	MaxWaiting = 50

	// cutAfter is when a request that a bot took, and did not end, is taken for cut.
	// It is longer than a use of a tool may last: while a bot is replaced, the new
	// one must not take for lost what the former one is still doing.
	cutAfter = 6 * time.Minute

	maxArguments = 64 << 10
	maxReason    = 500 // characters
)

// CallState is where a request is. One that is over is deleted, with what it said.
type CallState string

// States of a request.
const (
	CallAsked    CallState = "asked"    // whoever is in charge has to decide
	CallApproved CallState = "approved" // the bot may do it, once
	CallRunning  CallState = "running"  // the bot took it
	CallRefused  CallState = "refused"  // and the bot has to hear why
)

// Call is something a bot asks to do with a tool. What is approved is exactly
// that: the bot does what this says, and not what its model says later.
type Call struct {
	ID        identity.BotToolCallID
	Tenant    identity.TenantID
	Bot       identity.WorkspaceID
	Tool      identity.BotToolID
	Owner     identity.UserID // who decides
	Room      identity.RoomID
	Message   identity.MessageID // the one the bot was answering
	Thread    identity.MessageID // of the conversation, as the bot calls it; zero for none
	Action    string
	Arguments json.RawMessage
	State     CallState
	Reason    string
	CreatedAt time.Time
	StartedAt time.Time // when the bot took it; zero before
}

// Ask is the input of a bot to do something.
type Ask struct {
	Tool      identity.BotToolID
	Room      identity.RoomID
	Message   identity.MessageID
	Thread    identity.MessageID
	Action    string
	Arguments json.RawMessage
}

// Validate checks the input.
func (a Ask) Validate() error {
	if !validAction(a.Action) {
		return errx.Validation("say which action it is").WithDetail("field", "action")
	}
	_, err := a.object()
	return err
}

// object returns the arguments written in one way only. A name given twice is one
// then, so nobody is shown a value and has another one used.
func (a Ask) object() (json.RawMessage, error) {
	if len(a.Arguments) > maxArguments {
		return nil, errx.Validation("what is asked to be approved takes at most 64 KB")
	}
	given := bytes.TrimSpace(a.Arguments)
	if len(given) == 0 || bytes.Equal(given, []byte("null")) {
		return json.RawMessage("{}"), nil
	}
	read := json.NewDecoder(bytes.NewReader(given))
	read.UseNumber() // a long number stays as it is
	var all map[string]any
	if err := read.Decode(&all); err != nil {
		return nil, errx.Validation("the arguments are a JSON object")
	}
	if _, err := read.Token(); !errors.Is(err, io.EOF) {
		return nil, errx.Validation("the arguments are a JSON object")
	}
	var out bytes.Buffer
	write := json.NewEncoder(&out)
	write.SetEscapeHTML(false)
	if err := write.Encode(all); err != nil {
		return nil, errx.Validation("the arguments are a JSON object")
	}
	return bytes.TrimSpace(out.Bytes()), nil
}

// Call returns the request.
func (a Ask) Call(tenant identity.TenantID, bot identity.WorkspaceID, owner identity.UserID, at time.Time) (Call, error) {
	with, err := a.object()
	return Call{
		ID: identity.NewBotToolCallID(), Tenant: tenant, Bot: bot, Tool: a.Tool, Owner: owner, Room: a.Room, Message: a.Message, Thread: a.Thread,
		Action: a.Action, Arguments: with, State: CallAsked, CreatedAt: at,
	}, err
}

// Over says whether it is from too long ago. One that was begun lasts from then, as
// the bot has to hear of it.
func (c Call) Over(now time.Time) bool {
	from := c.CreatedAt
	if c.State == CallRunning {
		from = c.StartedAt
	}
	return !now.Before(from.Add(DecideIn))
}

// Goes says whether the bot has something to do about it now.
func (c Call) Goes(now time.Time) bool {
	return c.State != CallAsked && (c.State != CallRunning || !now.Before(c.StartedAt.Add(cutAfter)))
}

// Argument is one of a request, as people read it.
type Argument struct {
	Name  string `json:"name"`
	Value string `json:"value"` // a text as it is, and anything else as JSON
}

// Given returns the arguments to show them. A page that read the JSON by itself
// would round a long number, and show another one.
func (c Call) Given() []Argument {
	var all map[string]json.RawMessage
	_ = json.Unmarshal(c.Arguments, &all)
	out := []Argument{}
	for _, name := range slices.Sorted(maps.Keys(all)) {
		a := Argument{Name: name}
		if json.Unmarshal(all[name], &a.Value) != nil || string(all[name]) == "null" {
			a.Value = string(all[name])
		}
		out = append(out, a)
	}
	return out
}

// Same says whether another request of the bot is for the same.
func (c Call) Same(x Call) bool {
	return c.Tool == x.Tool && c.Owner == x.Owner && c.Room == x.Room && c.Thread == x.Thread && c.Action == x.Action && bytes.Equal(c.Arguments, x.Arguments)
}

// Decision is what whoever is in charge says of a request.
type Decision struct {
	Approve bool
	Reason  string // why not; the bot reads it
	// Always lets the bot do that by itself from now on. Not what takes something
	// away.
	Always bool
}

// Validate checks the input.
func (d Decision) Validate() error {
	if len([]rune(d.Reason)) > maxReason {
		return errx.Validation("a reason has at most 500 characters").WithDetail("field", "reason")
	}
	if d.Always && !d.Approve {
		return errx.Validation("only what is approved may go on without asking").WithDetail("field", "always")
	}
	return nil
}

// why is the reason as it is kept.
func (d Decision) why() string { return strings.TrimSpace(strings.ReplaceAll(d.Reason, "\x00", "")) }

// Decide returns the request once it is decided, and whether the bot has to hear
// of it. Of one refused without a reason there is nothing to do.
func (c Call) Decide(d Decision) (Call, bool) {
	if d.Approve {
		c.State = CallApproved
		return c, true
	}
	c.State, c.Reason = CallRefused, d.why()
	return c, c.Reason != ""
}

// CallView is a request as whoever decides sees it.
type CallView struct {
	Call
	Title  string // of the tool
	Name   string // of the bot
	Handle string
	Kind   Kind
	// Always is whether they may say that it need not ask again.
	Always bool
}

// ErrNoCall is for a request that is not there: of someone else, over, or from
// too long ago.
func ErrNoCall() error { return errx.NotFound("this is no longer waiting for anyone") }
