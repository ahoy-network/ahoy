package iam

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Commands is the provisioning use case.
type Commands interface {
	// Provision ensures the identity provider matches spec and remembers the
	// result for the tenant.
	Provision(ctx context.Context, tenant identity.TenantID, spec Spec) (Result, error)
}

// Queries reads what was provisioned.
type Queries interface {
	// Provisioned returns the stored result, or NotFound when never provisioned.
	Provisioned(ctx context.Context, tenant identity.TenantID) (Result, error)
}

// Provisioner talks to the identity provider's management API. Ensure must be
// idempotent: it finds by name, creates what is missing and converges what
// differs.
type Provisioner interface {
	Ensure(ctx context.Context, spec Spec) (Result, error)
}

// Repository stores the provisioning result per tenant.
type Repository interface {
	Save(ctx context.Context, tenant identity.TenantID, result Result) error
	Find(ctx context.Context, tenant identity.TenantID) (Result, error)
}
