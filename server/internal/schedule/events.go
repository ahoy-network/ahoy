package schedule

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Event types. None carries the text. Sending one is a message.posted.
const (
	EventCreated = "schedule.created"
	EventDeleted = "schedule.deleted"
	EventStopped = "schedule.stopped"
)

// Changed v1 is the payload of the three. Add fields freely; renaming or
// removing one means v2.
type Changed struct {
	Schedule identity.ScheduleID `json:"schedule"`
	Room     identity.RoomID     `json:"room"`
	User     identity.UserID     `json:"user"`
}

// NewCreated is published when someone leaves a message for later.
func NewCreated(s Schedule) event.Event {
	return newEvent(EventCreated, s, "Left a message to be sent later", s.CreatedAt)
}

// NewDeleted is published when its author deletes it.
func NewDeleted(s Schedule, at time.Time) event.Event {
	return newEvent(EventDeleted, s, "Deleted a message that was to be sent later", at)
}

// NewStopped is published when it cannot be sent any more, because its author
// may not write there.
func NewStopped(s Schedule, at time.Time) event.Event {
	return newEvent(EventStopped, s, "Could not send a message left for later, for lack of permission", at)
}

func newEvent(typ string, s Schedule, summary string, at time.Time) event.Event {
	return event.New(typ, 1, s.Tenant, event.Actor{Tenant: s.Tenant, User: s.User},
		event.Subject{Kind: "schedule", ID: s.ID.String()}, summary, at, Changed{Schedule: s.ID, Room: s.Room, User: s.User})
}
