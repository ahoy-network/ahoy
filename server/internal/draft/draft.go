// Package draft is the Drafts domain: what an agent wrote and waits for its
// owner, who sends, rewrites or drops it. Nobody else sees it.
package draft

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/file"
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
	OriginFile   Origin = "file"   // the agent sends files, and its owner approves each one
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

// Draft is a message of an agent of Owner, or for them, that is not sent.
type Draft struct {
	ID          identity.DraftID
	Tenant      identity.TenantID // of the room
	Owner       identity.UserID
	Workspace   identity.WorkspaceID
	Room        identity.RoomID
	Message     identity.MessageID // what it answers; zero for files that answer nothing
	Thread      identity.MessageID // where it goes; zero outside a thread
	Origin      Origin
	State       State
	Body        string // empty until it is written, and once it is decided
	Files       []file.Info
	Tool        string // what the agent runs on
	ClientKey   string // of the agent that answered; may be empty
	Sent        identity.MessageID
	CreatedAt   time.Time
	UpdatedAt   time.Time
	DeliveredAt *time.Time // when the agent heard that it was asked
	// ToOutside says that it goes to whoever is outside in its thread.
	ToOutside bool
	Edited    bool   // its owner changed the text of the agent before sending it
	Reason    string // why its owner did not send it, when they said
	Tell      Tell
}

// Tell is what the agent has to hear of what its owner decided.
type Tell string

// Tells.
const (
	TellNothing Tell = ""     // or it has heard already
	TellWake    Tell = "wake" // it is woken for it
	TellRead    Tell = "read" // the next time it reads its inbox
)

// Decline is the input of an owner who does not send a draft.
type Decline struct{ Reason string }

// MaxReasonLen is the longest reason, in characters.
const MaxReasonLen = 500

// Validate checks the input.
func (d Decline) Validate() error {
	if len([]rune(d.Reason)) > MaxReasonLen {
		return errx.Validation("a reason has at most 500 characters").WithDetail("field", "reason")
	}
	return nil
}

// Decided is a draft that the agent hears of: what its owner did with it.
type Decided struct {
	Draft
	Room    room.Room
	Said    message.Message // what it became; empty when it was not sent, or is gone
	Answers message.Message // empty when it answered nothing, or that is gone
}

// Agent is who wrote it, or is to.
func (d Draft) Agent() room.Participant {
	return room.Participant{User: d.Owner, Workspace: d.Workspace}
}

// Post is the message that sends the draft, and who signs it: the person who
// asked for help, or the agent that answered. Its key makes sending it twice
// harmless.
func (d Draft) Post() (room.Participant, message.Post) {
	p := message.Post{Body: d.Body, Thread: d.Thread, ClientKey: "draft-" + d.ID.String(), ToOutside: d.ToOutside}
	if len(d.Files) > 0 {
		p.Files, p.Draft = file.IDs(d.Files), d.ID
	}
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
	d.State, d.Body, d.Files, d.UpdatedAt = StateDropped, "", nil, at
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
	Body  string
	Files []identity.FileID // uploaded by the agent
	Tool  string            // set by the transport, never by a request body
}

// Validate checks the input.
func (w Written) Validate() error { return message.Post{Body: w.Body, Files: w.Files}.Validate() }

// Send is the input to send a draft: the text its owner read, or rewrote. Its
// files go as they are.
type Send struct {
	Body string
	// Outside sends an answer they asked for to whoever is outside in the thread.
	// One of the agent goes where the agent said.
	Outside bool
}

// Validate checks the input.
func (s Send) Validate() error { return message.ValidateBody(s.Body) }

// View is a draft with what it is about. Said and By are empty when it answers
// nothing. To are the others in the direct message it goes to, when it answers
// nothing or has files.
type View struct {
	Draft
	Agent room.Named
	Room  room.Room
	Said  message.Message
	By    room.Named
	To    []room.Profile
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
	Untold    bool   // only what was decided and the agent has to hear
}

// Open are the states of a draft that is not decided.
func Open() []State { return []State{StateAsked, StateReady, StateSending} }
