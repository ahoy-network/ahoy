package draft

import (
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Event types.
const (
	EventAsked   = "draft.asked"
	EventReady   = "draft.ready"
	EventSent    = "draft.sent"
	EventDropped = "draft.dropped"
)

// Moved v1 is the payload of every event of a draft. Add fields freely;
// renaming or removing one means v2.
type Moved struct {
	Draft     identity.DraftID     `json:"draft"`
	Owner     identity.UserID      `json:"owner"`
	Workspace identity.WorkspaceID `json:"workspace"`
	Room      identity.RoomID      `json:"room"`
	Message   identity.MessageID   `json:"message"`
	Origin    Origin               `json:"origin"`
}

// NewAsked is published when a person asks an agent for an answer.
func NewAsked(d Draft) event.Event {
	return newEvent(EventAsked, d, person(d), "Asked an agent to prepare an answer")
}

// NewReady is published when the agent leaves an answer for its owner.
func NewReady(d Draft) event.Event {
	by := person(d)
	by.Workspace = d.Workspace
	return newEvent(EventReady, d, by, "Left an answer for its owner to send")
}

// NewSent is published when the owner sends it.
func NewSent(d Draft) event.Event {
	return newEvent(EventSent, d, person(d), "Sent an answer an agent prepared")
}

// NewDropped is published when it will not be sent.
func NewDropped(d Draft) event.Event {
	return newEvent(EventDropped, d, person(d), "Dropped an answer of an agent")
}

func person(d Draft) event.Actor { return event.Actor{Tenant: d.Tenant, User: d.Owner} }

func newEvent(typ string, d Draft, by event.Actor, summary string) event.Event {
	return event.New(typ, 1, d.Tenant, by, event.Subject{Kind: "draft", ID: d.ID.String()}, summary, d.UpdatedAt, Moved{
		Draft: d.ID, Owner: d.Owner, Workspace: d.Workspace, Room: d.Room, Message: d.Message, Origin: d.Origin,
	})
}
