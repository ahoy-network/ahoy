package team

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Event types. Other domains subscribe to them in bootstrap.
const (
	EventEntered = "team.entered"
)

// Entered v1. Add fields freely; renaming or removing one means v2. Name and
// Email may be empty.
type Entered struct {
	User         identity.UserID         `json:"user"`
	Organization identity.OrganizationID `json:"organization"`
	Name         string                  `json:"name"`
	Email        string                  `json:"email"`
}

// NewEntered is published when someone who was already signed in enters a team
// for the first time.
func NewEntered(t Team, v Visitor, at time.Time) event.Event {
	return event.New(EventEntered, 1, t.Tenant, event.Actor{Tenant: t.Tenant, User: v.User},
		event.Subject{Kind: "person", ID: v.User.String()}, "Entered the server", at,
		Entered{User: v.User, Organization: t.Organization, Name: v.Name, Email: v.Email})
}
