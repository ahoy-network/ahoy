package picture

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// EventChanged is published when a subject gets, replaces or loses its picture.
const EventChanged = "picture.changed"

// Changed v1. Add fields freely; renaming or removing one means v2.
type Changed struct {
	Kind      Kind                 `json:"kind"`
	User      identity.UserID      `json:"user"`      // of a person's
	Workspace identity.WorkspaceID `json:"workspace"` // of an agent's
	Removed   bool                 `json:"removed"`
}

// NewChanged builds the event for what user did to the picture of subject.
func NewChanged(tenant identity.TenantID, user identity.UserID, subject Subject, removed bool, at time.Time) event.Event {
	summary := "Changed the picture of "
	if removed {
		summary = "Removed the picture of "
	}
	names := map[Kind]string{KindPerson: "their profile", KindAgent: "an agent", KindTeam: "the team"}
	return event.New(EventChanged, 1, tenant, event.Actor{Tenant: tenant, User: user},
		event.Subject{Kind: string(subject.Kind), ID: subject.ID(tenant)}, summary+names[subject.Kind], at,
		Changed{Kind: subject.Kind, User: subject.User, Workspace: subject.Workspace, Removed: removed})
}
