// Package audit is the append-only log of what happened. No domain calls it:
// it subscribes to every event, so publishing one is what gets it logged.
package audit

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Entry is one line of the log. ID is the event's, so recording it twice has
// no effect. A zero ActorUser is the system; ActorWorkspace is set when an
// agent acted for ActorUser.
type Entry struct {
	ID             identity.EventID
	Tenant         identity.TenantID
	ActorTenant    identity.TenantID
	ActorUser      identity.UserID
	ActorWorkspace identity.WorkspaceID
	Action         string
	SubjectKind    string
	SubjectID      string
	Summary        string
	OccurredAt     time.Time
}

// Validate checks the input.
func (e Entry) Validate() error {
	if e.ID.IsZero() || e.Tenant.IsZero() || e.Action == "" || e.SubjectKind == "" || e.SubjectID == "" || e.OccurredAt.IsZero() {
		return errx.Validation("audit entry needs id, tenant, action, subject and time")
	}
	return nil
}

// Filter narrows a listing to one subject; empty lists the whole tenant.
type Filter struct {
	SubjectKind string
	SubjectID   string
}
