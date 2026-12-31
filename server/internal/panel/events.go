package panel

import (
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// EventChanged is published when a panel is shown, hidden, or opened to guests.
const EventChanged = "panel.changed"

// Changed v1. Add fields freely; renaming or removing one means v2.
type Changed struct {
	Source identity.NoticeSourceID `json:"source"`
	Page   string                  `json:"page"`
	Room   identity.RoomID         `json:"room"`
	User   identity.UserID         `json:"user"`
	Shown  bool                    `json:"shown"`
	Guests bool                    `json:"guests"`
}

// NewChanged says what was decided about a panel.
func NewChanged(p Panel) event.Event {
	summary := "Hid a panel of a connector in a channel"
	switch {
	case p.Shown && p.Guests:
		summary = "Showed a panel of a connector in a channel, to its guests too"
	case p.Shown:
		summary = "Showed a panel of a connector in a channel"
	}
	return event.New(EventChanged, 1, p.Tenant, event.Actor{Tenant: p.Tenant, User: p.UpdatedBy},
		event.Subject{Kind: "notice_source", ID: p.Source.String()}, summary, p.UpdatedAt,
		Changed{Source: p.Source, Page: p.Page, Room: p.Room, User: p.UpdatedBy, Shown: p.Shown, Guests: p.Guests})
}
