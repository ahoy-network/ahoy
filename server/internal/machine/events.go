package machine

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Event types.
const (
	EventSignedIn     = "machine.signed_in"
	EventRevoked      = "machine.revoked"
	EventLimitChanged = "machine.limit_changed"
)

// SignedIn v1. Add fields freely; renaming or removing one means v2.
type SignedIn struct {
	Machine identity.MachineID `json:"machine"`
	User    identity.UserID    `json:"user"`
}

// NewSignedIn builds the event for a machine a person just signed in from.
func NewSignedIn(m Machine) event.Event {
	return event.New(EventSignedIn, 1, m.Tenant, actor(m), subject(m), "Signed in from a machine", m.CreatedAt,
		SignedIn{Machine: m.ID, User: m.User})
}

// Revoked v1. Add fields freely; renaming or removing one means v2.
type Revoked struct {
	Machine identity.MachineID `json:"machine"`
	User    identity.UserID    `json:"user"`
}

// NewRevoked builds the event for a machine a person just signed out of.
func NewRevoked(m Machine, at time.Time) event.Event {
	return event.New(EventRevoked, 1, m.Tenant, actor(m), subject(m), "Signed out of a machine", at,
		Revoked{Machine: m.ID, User: m.User})
}

// LimitChanged v1. Add fields freely; renaming or removing one means v2. It does
// not name the team: the event belongs to another one of the person's, maybe.
type LimitChanged struct {
	Machine identity.MachineID `json:"machine"`
	User    identity.UserID    `json:"user"`
}

// NewLimitChanged builds the event for a machine that now serves other teams.
func NewLimitChanged(m Machine, at time.Time) event.Event {
	summary := "Limited a machine to one server"
	if m.Only.IsZero() {
		summary = "Let a machine work in every server"
	}
	return event.New(EventLimitChanged, 1, m.Tenant, actor(m), subject(m), summary, at, LimitChanged{Machine: m.ID, User: m.User})
}

func actor(m Machine) event.Actor     { return event.Actor{Tenant: m.Tenant, User: m.User} }
func subject(m Machine) event.Subject { return event.Subject{Kind: "machine", ID: m.ID.String()} }
