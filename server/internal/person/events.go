package person

import (
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Event types.
const (
	EventJoined         = "person.joined"
	EventHandleChanged  = "person.handle_changed"
	EventProfileChanged = "person.profile_changed"
)

// Joined v1. Add fields freely; renaming or removing one means v2.
type Joined struct {
	User   identity.UserID `json:"user"`
	Handle string          `json:"handle"`
}

// HandleChanged v1.
type HandleChanged struct {
	User identity.UserID `json:"user"`
	From string          `json:"from"`
	To   string          `json:"to"`
}

// ProfileChanged v1. Changed names the fields, never what they say.
type ProfileChanged struct {
	User    identity.UserID `json:"user"`
	Changed []string        `json:"changed"`
}

// NewJoined is published on a person's first sign-in.
func NewJoined(p Person) event.Event {
	return newEvent(EventJoined, p, "Joined as @"+p.Handle, p.CreatedAt, Joined{User: p.User, Handle: p.Handle})
}

// NewHandleChanged is published when p, already renamed, had handle from.
func NewHandleChanged(p Person, from string, at time.Time) event.Event {
	return newEvent(EventHandleChanged, p, "Changed handle from @"+from+" to @"+p.Handle, at,
		HandleChanged{User: p.User, From: from, To: p.Handle})
}

// NewProfileChanged is published when p changed those fields of their profile.
func NewProfileChanged(p Person, changed []string, at time.Time) event.Event {
	return newEvent(EventProfileChanged, p, "Changed their profile: "+strings.Join(changed, ", "), at,
		ProfileChanged{User: p.User, Changed: changed})
}

func newEvent(typ string, p Person, summary string, at time.Time, payload any) event.Event {
	return event.New(typ, 1, p.Tenant, event.Actor{Tenant: p.Tenant, User: p.User},
		event.Subject{Kind: "person", ID: p.User.String()}, summary, at, payload)
}
