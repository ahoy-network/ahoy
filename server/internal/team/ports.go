package team

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Queries ask the identity provider. An error means the answer is unknown:
// callers refuse, and never take it for "not in the team".
type Queries interface {
	Standing(ctx context.Context, tenant identity.TenantID, user identity.UserID) (Standing, error)
	// Active returns everyone who is in the team.
	Active(ctx context.Context, tenant identity.TenantID) ([]identity.UserID, error)
}
