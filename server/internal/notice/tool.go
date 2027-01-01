package notice

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

const (
	// ReplyTool is the tool that every app has: it writes to who is outside.
	ReplyTool = "reply"
	// MessageArgument is what an agent says besides the arguments of the app: the
	// message it attends to. No tool of an app may ask for it.
	MessageArgument = "message_id"

	// MaxTools is how many tools an app may have, and the others are of each one.
	MaxTools          = 30
	MaxDescriptionLen = 1000
	MaxSchemaBytes    = 16 << 10
	MaxArgumentsBytes = 64 << 10
	MaxResultLen      = 32_000

	// AnswerIn is how long an app has to do what it is asked, from the moment it
	// may take it. Later, nobody waits for it.
	AnswerIn = 20 * time.Second
)

// Audience is who a tool may be used for.
type Audience string

// Audiences.
const (
	// ForTeam is a tool that is not there in the thread of someone outside.
	ForTeam Audience = "team"
	// ForCustomer is one that only does what is of whoever it is used for. The
	// app limits it, by who Ahoy says that they are.
	ForCustomer Audience = "customer"
)

// Tool is something an app can do for an agent, as the app says.
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Input       json.RawMessage `json:"input"` // the JSON Schema of an object
	For         Audience        `json:"for"`
	// Delicate is whether it does what cannot be undone, costs money or matters to
	// someone. Nil when the app does not say, and then it may be.
	Delicate *bool `json:"delicate,omitempty"`
}

// Harmless reports whether the app says that nothing serious comes of it.
func (t Tool) Harmless() bool { return t.Delicate != nil && !*t.Delicate }

var toolName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,29}$`)

// Validate checks the input.
func (t Tool) Validate() error {
	invalid := func(why string) error {
		return errx.Validation("tool "+word(t.Name)+": "+why).WithDetail("field", "tools")
	}
	switch {
	case !toolName.MatchString(t.Name):
		return invalid("the name is 1-30 lowercase letters, digits and underscores, and begins with a letter")
	case t.Name == ReplyTool:
		return invalid("every connector has it already; what it sends comes in the outbox")
	case strings.TrimSpace(t.Description) == "" || len([]rune(t.Description)) > MaxDescriptionLen:
		return invalid("the description is required and at most 1000 characters")
	case t.For != "" && t.For != ForTeam && t.For != ForCustomer:
		return invalid("for is team or customer")
	case len(t.Input) == 0:
		return nil
	case len(t.Input) > MaxSchemaBytes:
		return invalid("the input takes at most 16 KB")
	}
	var schema struct {
		Type       string                     `json:"type"`
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if json.Unmarshal(t.Input, &schema) != nil || schema.Type != "object" && schema.Type != "" {
		return invalid("the input is a JSON Schema of an object")
	}
	if _, taken := schema.Properties[MessageArgument]; taken {
		return invalid(MessageArgument + " is a name of Ahoy: call that argument something else")
	}
	return nil
}

// Tools is everything an app can do.
type Tools []Tool

// Validate checks the input.
func (t Tools) Validate() error {
	if len(t) > MaxTools {
		return errx.Validation("a connector has at most 30 tools").WithDetail("field", "tools")
	}
	seen := map[string]bool{}
	for _, x := range t {
		if err := x.Validate(); err != nil {
			return err
		}
		if seen[x.Name] {
			return errx.Validation("two tools are called "+x.Name).WithDetail("field", "tools")
		}
		seen[x.Name] = true
	}
	return nil
}

// Tidy fills what was left out.
func (t Tools) Tidy() Tools {
	out := make(Tools, len(t))
	for i, x := range t {
		x.Description = strings.TrimSpace(strings.ReplaceAll(x.Description, "\x00", ""))
		if x.For == "" {
			x.For = ForTeam
		}
		x.Input = schemaOf(x.Input)
		out[i] = x
	}
	return out
}

// schemaOf is what agents are shown, whose protocol wants the type written.
func schemaOf(input json.RawMessage) json.RawMessage {
	schema := map[string]json.RawMessage{}
	_ = json.Unmarshal(input, &schema)
	if len(schema["type"]) > 0 {
		return input
	}
	if schema == nil {
		schema = map[string]json.RawMessage{}
	}
	schema["type"] = json.RawMessage(`"object"`)
	out, err := json.Marshal(schema)
	if err != nil {
		return json.RawMessage(`{"type":"object"}`)
	}
	return out
}

// replying is the tool every app has.
var replying = Tool{
	Name:        ReplyTool,
	Description: "Send your answer to the person outside of the team who is in this conversation. They read exactly this text, and your team reads it too. If the result says waits_for_owner, a person has to approve it: do not send it again.",
	Input:       json.RawMessage(`{"type":"object","properties":{"text":{"type":"string","description":"what to say to them; it may be left out when there are files"},"files":{"type":"array","items":{"type":"string"},"description":"ids that upload_file returned, up to 10"}},"additionalProperties":false}`),
	For:         ForCustomer,
}

// Offers returns all the tools of an app; none of a hook, which nobody calls.
func (s Source) Offers() Tools {
	if s.Kind != KindApp {
		return nil
	}
	return append(Tools{replying}, s.Tools...)
}

// Slug is the name of the source as the ones of its tools begin.
func (s Source) Slug() string {
	var out strings.Builder
	for _, r := range strings.ToLower(s.Name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			out.WriteRune(r)
		case out.Len() > 0 && !strings.HasSuffix(out.String(), "_"):
			out.WriteByte('_')
		}
		if out.Len() == 20 {
			break
		}
	}
	if slug := strings.Trim(out.String(), "_"); slug != "" {
		return slug
	}
	return "connector"
}

// Grant is how an agent may use a tool.
type Grant string

// Grants.
const (
	GrantFree Grant = "free" // by itself
	GrantAsk  Grant = "ask"  // its owner decides each time
)

// Link is what an agent has of a source: its messages and, when it may act, some
// of its tools. Without grants it is only told.
type Link struct {
	Tenant    identity.TenantID
	Source    identity.NoticeSourceID
	Workspace identity.WorkspaceID
	Owner     identity.UserID // when it was made; handed over, the agent has nothing
	Grants    map[string]Grant
	CreatedAt time.Time
}

// LinkView is a link as who manages the room sees it.
type LinkView struct {
	Link
	Agent room.Named
}

// Linked is a source with what an agent has of it.
type Linked struct {
	Source Source
	Link   Link
}

// Grants is the input to link an agent, by the name of each tool.
type Grants map[string]Grant

// Validate checks the input.
func (g Grants) Validate() error {
	if len(g) > MaxTools+1 {
		return errx.Validation("too many tools").WithDetail("field", "tools")
	}
	for name, how := range g {
		if how != GrantFree && how != GrantAsk {
			return errx.Validation("tool "+word(name)+" is free or ask").WithDetail("field", "tools")
		}
	}
	return nil
}

// Offered is a tool that an agent may use now.
type Offered struct {
	Name   string // what the agent calls it
	Source Source
	Tool   Tool
	Grant  Grant
}

// Replies reports whether it is the tool to answer who is outside. What it says
// is a message, and goes through the outbox.
func (o Offered) Replies() bool { return o.Tool.Name == ReplyTool }

// Used is what an agent gets of a tool it used. One that replies has only where:
// the caller posts it.
type Used struct {
	Offered Offered
	Room    identity.RoomID
	Thread  identity.MessageID
	Call    Call
}

// Customer is someone outside. Two apps may use the same id for two people, so
// it only means something with the source they write through.
type Customer struct {
	Via  identity.NoticeSourceID
	ID   string
	Name string
}

// CallState is what became of a call.
type CallState string

// States of a call.
const (
	CallAsked   CallState = "asked"   // its owner has to decide
	CallQueued  CallState = "queued"  // the app may take it
	CallTaken   CallState = "taken"   // the app has it
	CallDone    CallState = "done"    // it did it
	CallFailed  CallState = "failed"  // it did not
	CallUnknown CallState = "unknown" // it took it, and never said
	CallRefused CallState = "refused" // by the owner; the result is why, when they said
	CallExpired CallState = "expired" // its owner did not decide in time
)

// Over reports whether nothing else is expected of it.
func (s CallState) Over() bool { return s != CallAsked && s != CallQueued && s != CallTaken }

// Call is something an agent asked an app to do. An app is given it once: to
// repeat a payment is worse than to ask whether it was made.
type Call struct {
	ID        identity.ConnectorCallID
	Tenant    identity.TenantID
	Source    identity.NoticeSourceID
	Room      identity.RoomID
	Message   identity.MessageID // the one the agent attends to; zero for none
	Thread    string             // as the app calls it, when it is one of its own
	Workspace identity.WorkspaceID
	Owner     identity.UserID
	ClientKey string
	Tool      string
	Arguments json.RawMessage
	Customer  Customer // fixed when it is made; empty when the team asks
	State     CallState
	Result    string
	Tell      Tell
	CreatedAt time.Time
	UpdatedAt time.Time
}

// DecideIn is how long the owner of an agent has to decide about a call. What it
// asks for may make no sense later.
const DecideIn = 24 * time.Hour

// Tell is what the agent has to hear of a call that its owner did not approve. Of
// an approved one it hears in the room.
type Tell string

// Tells.
const (
	TellNothing Tell = ""     // or it has heard already
	TellWake    Tell = "wake" // it is woken for it
	TellRead    Tell = "read" // the next time it reads its inbox
)

// Decision is what the owner of an agent says about a call.
type Decision struct {
	Approve bool
	Reason  string // why not; the agent reads it
	// Always lets the agent use that tool by itself from now on, as its owner
	// may choose in the channel. Only a harmless one.
	Always bool
}

// Validate checks the input.
func (d Decision) Validate() error {
	if len([]rune(d.Reason)) > 500 {
		return errx.Validation("a reason has at most 500 characters").WithDetail("field", "reason")
	}
	if d.Always && !d.Approve {
		return errx.Validation("only what is approved may go on without asking").WithDetail("field", "always")
	}
	return nil
}

// CallView is a call as the owner of the agent sees it.
type CallView struct {
	Call
	Source string // the name of the app
	Agent  room.Named
	// Always is whether its owner may say that it need not ask again.
	Always bool
	// The message the agent attended to, and where it is. Empty when it attended
	// to none, or that is gone.
	Attended message.Message
	Where    room.Room
}

// Requested is a call as the app gets it.
type Requested struct {
	Call
	Agent room.Named
	// Attends is Message when the app brought it from outside; zero otherwise.
	Attends identity.MessageID
}

// Ask is the input of an agent to use a tool.
type Ask struct {
	Name string // as it was offered
	// Messages are the ones the agent attends to, of one conversation. They say
	// where it is and whom it is for.
	Messages  []identity.MessageID
	Arguments json.RawMessage
	ClientKey string // the same one again is the same call
	// Trusted is that whoever is in charge of the agent gives it, with someone
	// outside, what it has with the team. No agent says it.
	Trusted bool
}

// Validate checks the input.
func (a Ask) Validate() error {
	if a.ClientKey == "" || len(a.ClientKey) > MaxWordLen {
		return errx.Validation("a call needs a key of its own").WithDetail("field", "client_key")
	}
	if len(a.Messages) > query.MaxLimit {
		return errx.Validation("too many messages at once")
	}
	if len(a.Arguments) > MaxArgumentsBytes {
		return errx.Validation("the arguments take at most 64 KB")
	}
	if got := bytes.TrimSpace(a.Arguments); len(got) > 0 && (got[0] != '{' || !json.Valid(got) || bytes.Contains(got, []byte(`\u0000`))) {
		return errx.Validation("the arguments are a JSON object")
	}
	return nil
}

// Object returns the arguments, which are at least an empty object.
func (a Ask) Object() json.RawMessage {
	if len(bytes.TrimSpace(a.Arguments)) == 0 {
		return json.RawMessage("{}")
	}
	return a.Arguments
}

// Report is what is said in the room of a call that was approved.
func (c Call) Report() string {
	what := "The request `" + c.Tool + "` was approved"
	switch c.State {
	case CallDone:
		what += " and done."
	case CallFailed:
		what += ", and it failed."
	default:
		what += ", and nobody knows whether it was done: look before asking again."
	}
	if c.Result != "" {
		what += "\n\n" + c.Result
	}
	return cut(what, message.MaxBodyLen)
}

// Outcome is the input of an app to say what became of a call.
type Outcome struct {
	Done bool
	Text string // the result, or why it failed
}

// Validate checks the input.
func (o Outcome) Validate() error {
	if len([]rune(o.Text)) > MaxResultLen {
		return errx.Validation("a result has at most 32000 characters")
	}
	if !o.Done && strings.TrimSpace(o.Text) == "" {
		return errx.Validation("say in error why it failed: the agent reads it").WithDetail("field", "error")
	}
	return nil
}

// Clean is the text as it is kept.
func (o Outcome) Clean() string { return strings.TrimSpace(strings.ReplaceAll(o.Text, "\x00", "")) }

// ErrNoTool is the answer to a tool that the agent does not have there, whether
// it exists or not.
func ErrNoTool() error { return errx.NotFound("there is no such tool in this conversation") }

// ErrAway is for an app that is not there to do anything.
func ErrAway(name string) error { return errx.Business(Away(name)) }

// Away says so.
func Away(name string) string { return name + " is not connected now, so nothing was done" }

// ErrNoCall is for a call that is not of whoever asks.
func ErrNoCall() error { return errx.NotFound("call not found") }
