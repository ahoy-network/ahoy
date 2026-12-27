package inbox

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Event types.
const (
	EventReceived  = "inbox.received"
	EventDecided   = "inbox.decided"
	EventReopened  = "inbox.reopened"
	EventWithdrawn = "inbox.withdrawn"
)

// Received v1. Add fields freely, here and below; renaming or removing one
// means v2.
type Received struct {
	Item      identity.InboxItemID `json:"item"`
	Owner     identity.UserID      `json:"owner"`
	Workspace identity.WorkspaceID `json:"workspace"`
	Room      identity.RoomID      `json:"room"`
	Message   identity.MessageID   `json:"message"`
	Reason    Reason               `json:"reason"`
	State     State                `json:"state"`
	Hold      Hold                 `json:"hold"`
}

// Decided v1. State is the new one.
type Decided struct {
	Item      identity.InboxItemID `json:"item"`
	Owner     identity.UserID      `json:"owner"`
	Workspace identity.WorkspaceID `json:"workspace"`
	Room      identity.RoomID      `json:"room"`
	Message   identity.MessageID   `json:"message"`
	State     State                `json:"state"`
	Hold      Hold                 `json:"hold"`
}

// Reopened v1.
type Reopened struct {
	Item      identity.InboxItemID `json:"item"`
	Owner     identity.UserID      `json:"owner"`
	Workspace identity.WorkspaceID `json:"workspace"`
	Room      identity.RoomID      `json:"room"`
	Message   identity.MessageID   `json:"message"`
}

// Withdrawn v1.
type Withdrawn struct {
	Item      identity.InboxItemID `json:"item"`
	Owner     identity.UserID      `json:"owner"`
	Workspace identity.WorkspaceID `json:"workspace"`
	Room      identity.RoomID      `json:"room"`
	Message   identity.MessageID   `json:"message"`
}

// NewReceived is published when author's message enters an inbox.
func NewReceived(i Item, author event.Actor) event.Event {
	summary := "Sent a message to an agent"
	switch {
	case i.State == StateAwaiting:
		summary += ", which waits for its owner's approval"
	case i.Hold != HoldNone:
		summary += " without waking it"
	}
	return newEvent(EventReceived, i, author, summary, i.CreatedAt, Received{
		Item: i.ID, Owner: i.Owner, Workspace: i.Workspace, Room: i.Room, Message: i.Message, Reason: i.Reason, State: i.State, Hold: i.Hold,
	})
}

// NewDecided is published when the owner acts on i, already changed.
func NewDecided(i Item, action Action) event.Event {
	summary := map[Action]string{
		ActionApprove: "Approved a message for an agent",
		ActionDeny:    "Denied a message for an agent",
		ActionAck:     "Closed a message for an agent",
	}[action]
	return newEvent(EventDecided, i, event.Actor{Tenant: i.Tenant, User: i.Owner}, summary, i.UpdatedAt, Decided{
		Item: i.ID, Owner: i.Owner, Workspace: i.Workspace, Room: i.Room, Message: i.Message, State: i.State, Hold: i.Hold,
	})
}

// NewReopened is published when author rewrites the message of i, which has to
// be approved again.
func NewReopened(i Item, author event.Actor) event.Event {
	return newEvent(EventReopened, i, author, "Rewrote a message for an agent, which waits for approval again", i.UpdatedAt, Reopened{
		Item: i.ID, Owner: i.Owner, Workspace: i.Workspace, Room: i.Room, Message: i.Message,
	})
}

// NewWithdrawn is published when i leaves the inbox because its message was
// deleted or the agent left the room.
func NewWithdrawn(i Item, at time.Time) event.Event {
	return newEvent(EventWithdrawn, i, event.Actor{}, "Withdrew a message from an agent", at, Withdrawn{
		Item: i.ID, Owner: i.Owner, Workspace: i.Workspace, Room: i.Room, Message: i.Message,
	})
}

func newEvent(typ string, i Item, by event.Actor, summary string, at time.Time, payload any) event.Event {
	return event.New(typ, 1, i.Tenant, by, event.Subject{Kind: "inbox_item", ID: i.ID.String()}, summary, at, payload)
}
