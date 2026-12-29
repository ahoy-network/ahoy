package notice

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Event types.
const (
	EventSourceCreated = "notice.source_created"
	EventSourceRemoved = "notice.source_removed"
)

// SourceCreated v1. Add fields freely; renaming or removing one means v2.
type SourceCreated struct {
	Source identity.NoticeSourceID `json:"source"`
	Room   identity.RoomID         `json:"room"`
	User   identity.UserID         `json:"user"`
}

// SourceRemoved v1. User is who had let it in.
type SourceRemoved struct {
	Source identity.NoticeSourceID `json:"source"`
	Room   identity.RoomID         `json:"room"`
	User   identity.UserID         `json:"user"`
}

// NewSourceCreated is published when someone lets a system into a room.
func NewSourceCreated(s Source) event.Event {
	return newEvent(EventSourceCreated, s, s.CreatedBy, "Let another system send notices to a channel", s.CreatedAt,
		SourceCreated{Source: s.ID, Room: s.Room, User: s.CreatedBy})
}

// NewSourceRemoved is published when by takes the system out.
func NewSourceRemoved(s Source, by identity.UserID, at time.Time) event.Event {
	return newEvent(EventSourceRemoved, s, by, "Stopped the notices of another system in a channel", at,
		SourceRemoved{Source: s.ID, Room: s.Room, User: s.CreatedBy})
}

func newEvent(typ string, s Source, by identity.UserID, summary string, at time.Time, payload any) event.Event {
	return event.New(typ, 1, s.Tenant, event.Actor{Tenant: s.Tenant, User: by},
		event.Subject{Kind: "notice_source", ID: s.ID.String()}, summary, at, payload)
}
