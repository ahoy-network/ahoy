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

// Administration changes teams in the identity provider. Every change is safe to
// repeat.
type Administration interface {
	// Found creates an organization with its owner. When it fails it leaves
	// none that anybody can enter.
	Found(ctx context.Context, name string, owner identity.UserID) (identity.OrganizationID, error)
	// Close ends an organization: nobody enters it again.
	Close(ctx context.Context, organization identity.OrganizationID) error
	Rename(ctx context.Context, tenant identity.TenantID, name string) error
	// Colleagues returns everyone who is in the team, with their role.
	Colleagues(ctx context.Context, tenant identity.TenantID) ([]Colleague, error)
	// SetRole leaves the person with that role and no other.
	SetRole(ctx context.Context, tenant identity.TenantID, user identity.UserID, role string) error
	// Expel takes the person and their roles out.
	Expel(ctx context.Context, tenant identity.TenantID, user identity.UserID) error
}

// Directory is the identity provider.
type Directory interface {
	Queries
	Administration
}

// Commands change teams and who is in them, one change of a team at a time.
type Commands interface {
	// Ensure registers the first team, or brings its organization up to date. A
	// new team gets a free address made from its name.
	Ensure(ctx context.Context, input Team) (Team, error)
	// Create makes a team owned by founder, for whom platform.Founders allows.
	Create(ctx context.Context, founder Visitor, input Create) (Team, error)
	Rename(ctx context.Context, tenant identity.TenantID, by identity.UserID, input Rename) (Team, error)
	ChangeRole(ctx context.Context, tenant identity.TenantID, by, user identity.UserID, input ChangeRole) error
	// Expel takes someone else out.
	Expel(ctx context.Context, tenant identity.TenantID, by, user identity.UserID) error
	// Leave takes the caller out. The only owner names an heir, and the last
	// person deletes the team.
	Leave(ctx context.Context, tenant identity.TenantID, user identity.UserID, input Leave) error
	// Join records that someone is in a team. An older Join never undoes a
	// later departure.
	Join(ctx context.Context, tenant identity.TenantID, user identity.UserID, at time.Time) error
}

// Places tell where someone may be.
type Places interface {
	// Enter returns the team at an address and what the person may do in it.
	// It is ErrNoTeam for whoever is not in it.
	Enter(ctx context.Context, visitor Visitor, slug string) (Place, error)
	// Admit is Enter for a team whose permissions the caller already knows: it
	// only checks that the person has not left.
	Admit(ctx context.Context, tenant identity.TenantID, user identity.UserID) (Admission, error)
	// Mine returns the teams of someone, oldest membership first.
	Mine(ctx context.Context, user identity.UserID) ([]Team, error)
	// HasLeft reports whether someone who was in the team is not any more.
	HasLeft(ctx context.Context, tenant identity.TenantID, user identity.UserID) (bool, error)
	// MayCreate reports whether someone may create a team, as it was a minute
	// ago at most. Commands.Create asks again.
	MayCreate(ctx context.Context, user identity.UserID) (bool, error)
	// Colleagues returns everyone who is in the team, with their role, as it was
	// a minute ago at most.
	Colleagues(ctx context.Context, tenant identity.TenantID) ([]Colleague, error)
	// Exists is false for a team that was deleted.
	Exists(ctx context.Context, tenant identity.TenantID) (bool, error)
}

// Repository stores the teams and their members.
type Repository interface {
	// Create returns false when the tenant, the organization or the address is
	// taken.
	Create(ctx context.Context, t Team) (bool, error)
	// Update changes the organization and the name. The address stays.
	Update(ctx context.Context, t Team) error
	// Delete hides the team for good and keeps its address taken.
	Delete(ctx context.Context, tenant identity.TenantID, at time.Time) error
	Get(ctx context.Context, tenant identity.TenantID) (Team, error)
	// Lock is Get, holding the team until the transaction ends.
	Lock(ctx context.Context, tenant identity.TenantID) (Team, error)

	Member(ctx context.Context, tenant identity.TenantID, user identity.UserID) (Member, error)
	// Join returns false when the person was in it already, or left after at.
	Join(ctx context.Context, tenant identity.TenantID, user identity.UserID, at time.Time) (bool, error)
	// Leave also records someone who was never seen in the team.
	Leave(ctx context.Context, tenant identity.TenantID, user identity.UserID, at time.Time) error
	// MarkRole records when the role of someone changed.
	MarkRole(ctx context.Context, tenant identity.TenantID, user identity.UserID, at time.Time) error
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

// Enrollment is Onboarding as the identity provider does it.
type Enrollment interface {
	Preview(ctx context.Context, token string) (Preview, error)
	Accept(ctx context.Context, input Acceptance) (Accepted, error)
}

// Onboarding is for someone who has no session yet: the token is all they have.
type Onboarding interface {
	Preview(ctx context.Context, token string) (Preview, error)
	// Accept brings the person into the team. They sign in afterwards.
	Accept(ctx context.Context, input Acceptance) error
}
