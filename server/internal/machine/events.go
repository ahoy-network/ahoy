package machine

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Event types.
const (
	EventSignedIn = "machine.signed_in"
	EventRevoked  = "machine.revoked"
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

func actor(m Machine) event.Actor     { return event.Actor{Tenant: m.Tenant, User: m.User} }
func subject(m Machine) event.Subject { return event.Subject{Kind: "machine", ID: m.ID.String()} }
