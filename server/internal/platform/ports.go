package platform

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// TenantResolver maps the iamkit organization of a verified token to the
// tenant Ahoy data is scoped by.
type TenantResolver interface {
	Resolve(ctx context.Context, organization identity.OrganizationID) (Tenant, error)
}

// Billing reports a tenant's billing state. Community: always "none".
type Billing interface {
	Status(ctx context.Context, tenant identity.TenantID) (BillingStatus, error)
}

// Plans exposes entitlements and enforces quotas. Community: unlimited.
type Plans interface {
	Current(ctx context.Context, tenant identity.TenantID) (Plan, error)
	// Allow returns an errx.Business error when creating delta more of the
	// resource would exceed the tenant's plan.
	Allow(ctx context.Context, tenant identity.TenantID, resource Resource, delta int) error
}

// Founders decides who may create a team. Community: whoever administers the
// first one.
type Founders interface {
	// Allow returns an errx.Forbidden or errx.Business error to refuse.
	Allow(ctx context.Context, user identity.UserID) error
}

// Signup decides how new accounts appear. Community: by invitation only.
type Signup interface {
	Policy(ctx context.Context) (SignupPolicy, error)
	Register(ctx context.Context, request SignupRequest) error
}
