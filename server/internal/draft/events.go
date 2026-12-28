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
	Files     []identity.FileID    `json:"files"` // that wait in it, or did
}

// NewAsked is published when a person asks an agent for an answer.
func NewAsked(d Draft) event.Event {
	return newEvent(EventAsked, d, []identity.FileID{}, person(d), "Asked an agent to prepare an answer")
}

// NewReady is published when the agent leaves a draft with those files for its
// owner.
func NewReady(d Draft, files []identity.FileID) event.Event {
	by := person(d)
	by.Workspace = d.Workspace
	return newEvent(EventReady, d, files, by, "Left something for its owner to send")
}

// NewSent is published when the owner sends it.
func NewSent(d Draft, files []identity.FileID) event.Event {
	return newEvent(EventSent, d, files, person(d), "Sent what an agent prepared")
}

// NewDropped is published when it will not be sent.
func NewDropped(d Draft, files []identity.FileID) event.Event {
	return newEvent(EventDropped, d, files, person(d), "Dropped what an agent prepared")
}

func person(d Draft) event.Actor { return event.Actor{Tenant: d.Tenant, User: d.Owner} }

func newEvent(typ string, d Draft, files []identity.FileID, by event.Actor, summary string) event.Event {
	return event.New(typ, 1, d.Tenant, by, event.Subject{Kind: "draft", ID: d.ID.String()}, summary, d.UpdatedAt, Moved{
		Draft: d.ID, Owner: d.Owner, Workspace: d.Workspace, Room: d.Room, Message: d.Message, Origin: d.Origin, Files: files,
	})
}
