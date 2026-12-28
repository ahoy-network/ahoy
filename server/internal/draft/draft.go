// Package draft is the Drafts domain: answers written by an agent that wait for
// its owner, who sends, rewrites or drops them. Nobody else sees them.
package draft

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// Origin is why there is a draft.
type Origin string

// Origins.
const (
	OriginAsked  Origin = "asked"  // the owner asked the agent for help with a message to them
	OriginReview Origin = "review" // the agent answered, and its owner reviews what it answers
)

// State is where a draft is.
type State string

// States.
const (
	StateAsked   State = "asked"   // the agent has not written it yet
	StateReady   State = "ready"   // for the owner to decide
	StateSending State = "sending" // decided; sending it again finishes what was cut short
	StateSent    State = "sent"
	StateDropped State = "dropped"
)

// Draft is an answer to a message, by an agent of Owner.
type Draft struct {
	ID          identity.DraftID
	Tenant      identity.TenantID // of the room
	Owner       identity.UserID
	Workspace   identity.WorkspaceID
	Room        identity.RoomID
	Message     identity.MessageID // what it answers
	Thread      identity.MessageID // where it goes; zero outside a thread
	Origin      Origin
	State       State
	Body        string // empty until it is written, and once it is decided
	Tool        string // what the agent runs on
	ClientKey   string // of the agent that answered; may be empty
	Sent        identity.MessageID
	CreatedAt   time.Time
	UpdatedAt   time.Time
	DeliveredAt *time.Time // when the agent heard that it was asked
}

// Agent is who wrote it, or is to.
func (d Draft) Agent() room.Participant {
	return room.Participant{User: d.Owner, Workspace: d.Workspace}
}

// Post is the message that sends the draft, and who signs it: the person who
// asked for help, or the agent that answered. Its key makes sending it twice
// harmless.
func (d Draft) Post() (room.Participant, message.Post) {
	p := message.Post{Body: d.Body, Thread: d.Thread, ClientKey: "draft-" + d.ID.String()}
	if d.Origin == OriginAsked {
		p.PreparedWith = d.Workspace
		return room.Participant{User: d.Owner}, p
	}
	p.Tool, p.ToSomeone, p.Reviewed = d.Tool, true, true
	return d.Agent(), p
}

// Drop returns the draft once nobody wants it, and whether it changed.
func (d Draft) Drop(at time.Time) (Draft, bool, error) {
	switch d.State {
	case StateDropped:
		return d, false, nil
	case StateSending, StateSent:
		return d, false, errx.Conflict("this draft was already sent")
	}
	d.State, d.Body, d.UpdatedAt = StateDropped, "", at
	return d, true, nil
}

// Ask is the input to ask an agent for help with a message.
type Ask struct{ Workspace identity.WorkspaceID }

// Validate checks the input.
func (a Ask) Validate() error {
	if a.Workspace.IsZero() {
		return errx.Validation("say which of your agents prepares it").WithDetail("field", "workspace_id")
	}
	return nil
}

// Written is what an agent prepared.
type Written struct {
	Body string
	Tool string // set by the transport, never by a request body
}

// Validate checks the input.
func (w Written) Validate() error { return message.Post{Body: w.Body}.Validate() }

// Send is the input to send a draft: the text its owner read, or rewrote.
type Send struct{ Body string }

// Validate checks the input.
func (s Send) Validate() error { return message.Post{Body: s.Body}.Validate() }

// View is a draft with what it is about.
type View struct {
	Draft
	Agent room.Named
	Room  room.Room
	Said  message.Message
	By    room.Named
}

// Filter selects drafts. Zero fields select everything.
type Filter struct {
	Owner     identity.UserID
	Workspace identity.WorkspaceID
	Message   identity.MessageID
	Rooms     []identity.RoomID // nil for any
	Drafts    []identity.DraftID
	States    []State
	Origin    Origin
	Key       string // the client key
	Unheard   bool   // only what the agent has not heard of
}

// Open are the states of a draft that is not decided.
func Open() []State { return []State{StateAsked, StateReady, StateSending} }
