package auth

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Event types. Other domains subscribe to them in bootstrap.
const (
	EventSignedIn  = "auth.signed_in"
	EventSignedOut = "auth.signed_out"
)

// SignedIn v1. Add fields freely; renaming or removing one means v2. Name and
// Email are empty when the provider's profile could not be read.
type SignedIn struct {
	User         identity.UserID         `json:"user"`
	Organization identity.OrganizationID `json:"organization"`
	Name         string                  `json:"name"`
	Email        string                  `json:"email"`
}

// SignedOut v1.
type SignedOut struct {
	User    identity.UserID    `json:"user"`
	Session identity.SessionID `json:"session"`
}

// NewSignedIn is published when a person signs in, from a browser or a program.
func NewSignedIn(s Session) event.Event {
	return event.New(EventSignedIn, 1, s.Tenant, actor(s), subject(s), "Signed in", s.CreatedAt,
		SignedIn{User: s.User, Organization: s.Organization, Name: s.Name, Email: s.Email})
}

// NewSignedOut is published when a person ends their session.
func NewSignedOut(s Session, at time.Time) event.Event {
	return event.New(EventSignedOut, 1, s.Tenant, actor(s), subject(s), "Signed out", at, SignedOut{User: s.User, Session: s.ID})
}

func actor(s Session) event.Actor     { return event.Actor{Tenant: s.Tenant, User: s.User} }
func subject(s Session) event.Subject { return event.Subject{Kind: "person", ID: s.User.String()} }
