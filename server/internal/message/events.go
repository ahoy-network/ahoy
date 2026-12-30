package message

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Event types. None carries the text: events are copied to the audit log,
// which outlives a deleted message.
const (
	EventPosted  = "message.posted"
	EventEdited  = "message.edited"
	EventDeleted = "message.deleted"
	// EventDelivered is that a message sent outside arrived, or could not.
	EventDelivered = "message.delivered"
)

// Target is someone mentioned. Workspace is zero for a person; for an agent,
// User is its owner.
type Target struct {
	User      identity.UserID      `json:"user"`
	Workspace identity.WorkspaceID `json:"workspace"`
}

// Posted v1. Rev is the conversation's after the change, here and below. Add
// fields freely; renaming or removing one means v2.
type Posted struct {
	Room      identity.RoomID      `json:"room"`
	Message   identity.MessageID   `json:"message"`
	Thread    identity.MessageID   `json:"thread"`
	Seq       int64                `json:"seq"`
	Rev       int64                `json:"rev"`
	User      identity.UserID      `json:"user"`
	Workspace identity.WorkspaceID `json:"workspace"`
	Mentions  []Target             `json:"mentions"`
	Files     []identity.FileID    `json:"files"`
}

// Edited v1. Mentions are the ones in the new text.
type Edited struct {
	Room     identity.RoomID    `json:"room"`
	Message  identity.MessageID `json:"message"`
	Rev      int64              `json:"rev"`
	Mentions []Target           `json:"mentions"`
}

// Deleted v1. Files are the ones it had.
type Deleted struct {
	Room    identity.RoomID    `json:"room"`
	Message identity.MessageID `json:"message"`
	Rev     int64              `json:"rev"`
	Files   []identity.FileID  `json:"files"`
}

// DeliveredOutside v1. Failed says that it could not be sent.
type DeliveredOutside struct {
	Room    identity.RoomID    `json:"room"`
	Message identity.MessageID `json:"message"`
	Rev     int64              `json:"rev"`
	Failed  bool               `json:"failed"`
}

// NewDelivered is published when it is known what became of m, sent outside.
func NewDelivered(m Message, rev int64, at time.Time) event.Event {
	failed := m.Delivery == DeliveryFailed
	summary := "Sent a message to someone outside"
	if failed {
		summary = "Could not send a message to someone outside"
	}
	return newEvent(EventDelivered, m, actor(m), summary, at, DeliveredOutside{Room: m.Room, Message: m.ID, Rev: rev, Failed: failed})
}

// NewPosted is published when m is said in the room called label.
func NewPosted(m Message, label string, rev int64) event.Event {
	summary := "Wrote in " + label
	if !m.Thread.IsZero() {
		summary = "Replied in a thread of " + label
	}
	if m.Notice() {
		summary = "Let a notice into " + label
	}
	return newEvent(EventPosted, m, actor(m), summary, m.CreatedAt, Posted{
		Room: m.Room, Message: m.ID, Thread: m.Thread, Seq: m.Seq, Rev: rev,
		User: m.Author.User, Workspace: m.Author.Workspace, Mentions: targets(m), Files: m.FileIDs(),
	})
}

// NewEdited is published when m, already changed, is rewritten.
func NewEdited(m Message, label string, rev int64, at time.Time) event.Event {
	return newEvent(EventEdited, m, actor(m), "Edited a message in "+label, at,
		Edited{Room: m.Room, Message: m.ID, Rev: rev, Mentions: targets(m)})
}

// NewDeleted is published when by deletes m, which had those files.
func NewDeleted(m Message, files []identity.FileID, label string, rev int64, by event.Actor, at time.Time) event.Event {
	return newEvent(EventDeleted, m, by, "Deleted a message in "+label, at, Deleted{Room: m.Room, Message: m.ID, Rev: rev, Files: files})
}

func actor(m Message) event.Actor {
	return event.Actor{Tenant: m.Author.Tenant, User: m.Author.User, Workspace: m.Author.Workspace}
}

func targets(m Message) []Target {
	out := make([]Target, len(m.Mentions))
	for i, x := range m.Mentions {
		out[i] = Target{User: x.User, Workspace: x.Workspace}
	}
	return out
}

func newEvent(typ string, m Message, by event.Actor, summary string, at time.Time, payload any) event.Event {
	return event.New(typ, 1, m.Tenant, by, event.Subject{Kind: "message", ID: m.ID.String()}, summary, at, payload)
}
