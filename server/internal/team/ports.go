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

// Invitations bring new people to the team, always as plain members.
type Invitations interface {
	// Invite returns the pending invitation of the email when there is one, and
	// Conflict for someone who is in the team.
	Invite(ctx context.Context, tenant identity.TenantID, email string) (Invited, error)
	// Revoke does nothing to an invitation that was accepted or is gone.
	Revoke(ctx context.Context, tenant identity.TenantID, id string) error
	// AcceptedBy returns who accepted an invitation, zero while nobody has.
	AcceptedBy(ctx context.Context, tenant identity.TenantID, id string) (identity.UserID, error)
}

// Onboarding is for someone who has no session yet: the token is all they have.
type Onboarding interface {
	Preview(ctx context.Context, token string) (Preview, error)
	// Accept brings the person into the team. They sign in afterwards.
	Accept(ctx context.Context, input Acceptance) error
}
