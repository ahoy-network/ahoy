package file

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// EventPolicyChanged is the type of the event of a new policy.
const EventPolicyChanged = "file.policy_changed"

// PolicyChanged v1. Add fields freely; renaming or removing one means v2.
type PolicyChanged struct {
	People     bool      `json:"people"`
	Agents     AgentRule `json:"agents"`
	MaxBytes   int64     `json:"max_bytes"`
	SpaceBytes int64     `json:"space_bytes"`
}

// NewPolicyChanged is published when admin changes what the team allows.
func NewPolicyChanged(tenant identity.TenantID, admin identity.UserID, p Policy, at time.Time) event.Event {
	return event.New(EventPolicyChanged, 1, tenant, event.Actor{Tenant: tenant, User: admin},
		event.Subject{Kind: "team", ID: tenant.String()}, "Changed who may send files", at, PolicyChanged(p))
}
