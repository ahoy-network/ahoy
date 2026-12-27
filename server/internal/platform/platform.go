// Package platform holds the open-core seams: the ports a hosted/commercial
// build replaces (tenant resolution, billing, plans and quotas, signup). The
// community edition ships single-tenant, no-op adapters (adapters/platformoss);
// a private ahoy-cloud module supplies real ones through platformmodule.
package platform

import "github.com/ahoy-network/ahoy/server/internal/identity"

// Edition names.
const (
	EditionCommunity = "community"
)

// Tenant is the unit of data isolation. Every table carries its ID.
type Tenant struct {
	ID   identity.TenantID
	Name string
}

// Resource is a quota-limited kind of thing.
type Resource string

// Resources that plans can limit.
const (
	ResourceWorkspace Resource = "workspace"
	ResourceRoom      Resource = "room"
)

// Unlimited is the limit value meaning "no limit".
const Unlimited = -1

// Plan is what a tenant is entitled to.
type Plan struct {
	Name   string
	Limits map[Resource]int
}

// BillingStatus is a tenant's billing state; community has none.
type BillingStatus struct {
	Plan  string
	State string // none | active | past_due | canceled
}

// SignupPolicy says whether and how new accounts can be created.
type SignupPolicy struct {
	Open bool
	Mode string // invitation | open
}

// SignupRequest is a request for a new account.
type SignupRequest struct {
	Email string
	Name  string
}
