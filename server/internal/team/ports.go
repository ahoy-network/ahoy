package team

import (
	"context"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Queries ask the identity provider. An error means the answer is unknown:
// callers refuse, and never take it for "not in the team".
type Queries interface {
	Standing(ctx context.Context, tenant identity.TenantID, user identity.UserID) (Standing, error)
	// Active returns everyone who is in the team.
	Active(ctx context.Context, tenant identity.TenantID) ([]identity.UserID, error)
}

// Commands keep the teams of this installation and who has been in each.
type Commands interface {
	// Ensure registers the team, or brings its organization and name up to
	// date. A new team gets a free address made from its name.
	Ensure(ctx context.Context, input Team) (Team, error)
	// Join records that someone is in a team. An older Join never undoes a
	// later Leave.
	Join(ctx context.Context, tenant identity.TenantID, user identity.UserID, at time.Time) error
	// Leave closes the door of a team to someone at once.
	Leave(ctx context.Context, tenant identity.TenantID, user identity.UserID, at time.Time) error
}

// Places tell where someone may be.
type Places interface {
	// Enter returns the team at an address and what the person may do in it.
	// It is ErrNoTeam for whoever is not in it.
	Enter(ctx context.Context, visitor Visitor, slug string) (Place, error)
	// Admit is Enter for a team whose permissions the caller already knows: it
	// only checks that the person has not left.
	Admit(ctx context.Context, tenant identity.TenantID, user identity.UserID) (Team, error)
	// Mine returns the teams of someone, oldest membership first.
	Mine(ctx context.Context, user identity.UserID) ([]Team, error)
}

// Repository stores the teams and their members.
type Repository interface {
	// Create returns false when the tenant, the organization or the address is
	// taken.
	Create(ctx context.Context, t Team) (bool, error)
	// Update changes the organization and the name. The address stays.
	Update(ctx context.Context, t Team) error
	Get(ctx context.Context, tenant identity.TenantID) (Team, error)

	Member(ctx context.Context, tenant identity.TenantID, user identity.UserID) (Member, error)
	// Join returns false when the person was in it already, or left after at.
	Join(ctx context.Context, tenant identity.TenantID, user identity.UserID, at time.Time) (bool, error)
	// Leave also records someone who was never seen in the team.
	Leave(ctx context.Context, tenant identity.TenantID, user identity.UserID, at time.Time) error
}

// Finder finds teams for someone whose tenant is not known yet. It returns
// nothing of what is inside a team.
type Finder interface {
	FindBySlug(ctx context.Context, slug string) (Team, error)
	FindByOrganization(ctx context.Context, organization identity.OrganizationID) (Team, error)
	// ListByUser returns the teams someone is in, oldest membership first.
	ListByUser(ctx context.Context, user identity.UserID) ([]Team, error)
}

// Store is what an adapter of the registry implements.
type Store interface {
	Repository
	Finder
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
