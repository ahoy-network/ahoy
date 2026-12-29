package connectedapp

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Event types.
const (
	EventConnected    = "connectedapp.connected"
	EventDisconnected = "connectedapp.disconnected"
)

// Connected v1. Add fields freely; renaming or removing one means v2.
type Connected struct {
	App  identity.ConnectedAppID `json:"app"`
	User identity.UserID         `json:"user"`
}

// NewConnected builds the event for an app a person just let in.
func NewConnected(a App) event.Event {
	return event.New(EventConnected, 1, a.Tenant, actor(a), subject(a), "Connected "+a.Name, a.ConnectedAt,
		Connected{App: a.ID, User: a.User})
}

// Disconnected v1. Add fields freely; renaming or removing one means v2.
type Disconnected struct {
	App  identity.ConnectedAppID `json:"app"`
	User identity.UserID         `json:"user"`
}

// NewDisconnected builds the event for an app that no longer acts for a person.
func NewDisconnected(a App, at time.Time) event.Event {
	return event.New(EventDisconnected, 1, a.Tenant, actor(a), subject(a), "Disconnected "+a.Name, at,
		Disconnected{App: a.ID, User: a.User})
}

func actor(a App) event.Actor { return event.Actor{Tenant: a.Tenant, User: a.User} }
func subject(a App) event.Subject {
	return event.Subject{Kind: "connected_app", ID: a.ID.String()}
}
