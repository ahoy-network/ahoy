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

// Guests says who only finds in a team what they share a channel with. Whoever is
// not in the team counts as one.
type Guests interface {
	IsGuest(ctx context.Context, tenant identity.TenantID, user identity.UserID) (bool, error)
	// Guests returns the ones who are in the team.
	Guests(ctx context.Context, tenant identity.TenantID) ([]identity.UserID, error)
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
	// Release takes a guest out who had no channel left at a moment. It does
	// nothing for anyone else, nor for a guest who arrived after it.
	Release(ctx context.Context, tenant identity.TenantID, by, user identity.UserID, at time.Time) error
	// While runs do for someone who has not left the team, and nobody takes them
	// out until the transaction ends. For anyone else it does nothing.
	While(ctx context.Context, tenant identity.TenantID, user identity.UserID, do func(context.Context) error) error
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
	// Recent is Queries.Standing as it was a minute ago at most. Leaving the
	// team and a role changed in Ahoy count at once.
	Recent(ctx context.Context, tenant identity.TenantID, user identity.UserID) (Standing, error)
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
	// Guests returns the ones who arrived and have not left.
	Guests(ctx context.Context, tenant identity.TenantID) ([]identity.UserID, error)
	// Join returns false when the person was in it already, or left after at.
	Join(ctx context.Context, tenant identity.TenantID, user identity.UserID, at time.Time, guest bool) (bool, error)
	// Leave also records someone who was never seen in the team.
	Leave(ctx context.Context, tenant identity.TenantID, user identity.UserID, at time.Time) error
	// Bar keeps someone who was taken out, and their email, from returning with
	// a link. Join ends it.
	Bar(ctx context.Context, tenant identity.TenantID, user identity.UserID, email string) error
	// Barred reports whether that happened to an email.
	Barred(ctx context.Context, tenant identity.TenantID, email string) (bool, error)
	// MarkRole records when the role of someone changed and whether it is that of
	// a guest, also before they arrive: that does not make them arrive.
	MarkRole(ctx context.Context, tenant identity.TenantID, user identity.UserID, at time.Time, guest bool) error

	Door(ctx context.Context, tenant identity.TenantID) (Door, error)
	SetDoor(ctx context.Context, tenant identity.TenantID, door Door) error
	AddInvitation(ctx context.Context, i Invitation) error
	// UpdateInvitation stores everything that changes after it was made: its
	// state, uses, end, who decided and the one of the identity provider.
	UpdateInvitation(ctx context.Context, i Invitation) error
	Invitation(ctx context.Context, tenant identity.TenantID, id identity.InvitationID) (Invitation, error)
	// Invitations returns the ones proposed or open, and the proposals that were
	// declined, newest first.
	Invitations(ctx context.Context, tenant identity.TenantID) ([]Invitation, error)
}

// Finder finds teams for someone whose tenant is not known yet, by what they
// are or hold: an address, an account, a token or an email.
type Finder interface {
	FindBySlug(ctx context.Context, slug string) (Team, error)
	FindByOrganization(ctx context.Context, organization identity.OrganizationID) (Team, error)
	// ListByUser returns the teams someone is in, oldest membership first.
	ListByUser(ctx context.Context, user identity.UserID) ([]Team, error)
	// FindInvitationByToken returns the one with the hash of a token, whatever
	// its state.
	FindInvitationByToken(ctx context.Context, hash []byte) (Invitation, error)
	// InvitationsFor returns the open ones for an email, in every team.
	InvitationsFor(ctx context.Context, email string) ([]Invitation, error)
}

// Store is what an adapter of the registry implements.
type Store interface {
	Repository
	Finder
}

// Inviting is how people of a team bring others in. What each may do depends on
// the Door, and on what they are in the team now.
type Inviting interface {
	Door(ctx context.Context, tenant identity.TenantID) (Door, error)
	SetDoor(ctx context.Context, tenant identity.TenantID, by identity.UserID, door Door) error
	// InviteByEmail leaves a proposal when an administrator has to approve it.
	InviteByEmail(ctx context.Context, tenant identity.TenantID, by identity.UserID, input InviteByEmail) (IssuedInvitation, error)
	InviteByLink(ctx context.Context, tenant identity.TenantID, by identity.UserID, input InviteByLink) (IssuedInvitation, error)
	// Pending returns the invitations that are proposed or can be used: all of
	// them to an administrator, and to anyone else their own. Whoever proposed
	// one that was declined sees that too, for a while.
	Pending(ctx context.Context, tenant identity.TenantID, by identity.UserID) ([]Invitation, error)
	// ToDecide counts the proposals that wait for by, who administers the team;
	// for anyone else there are none. It asks who they are only when there is one.
	ToDecide(ctx context.Context, tenant identity.TenantID, by identity.UserID) (int, error)
	// Decide approves or declines a proposal. Deciding the same again changes
	// nothing.
	Decide(ctx context.Context, tenant identity.TenantID, by identity.UserID, id identity.InvitationID, approve bool) (IssuedInvitation, error)
	// Renew gives an email another token, which replaces the one it had.
	Renew(ctx context.Context, tenant identity.TenantID, by identity.UserID, id identity.InvitationID) (IssuedInvitation, error)
	// Withdraw ends an invitation: an administrator any, anyone else their own.
	Withdraw(ctx context.Context, tenant identity.TenantID, by identity.UserID, id identity.InvitationID) error
}

// Joining is how someone gets into a team they are not in.
type Joining interface {
	PreviewLink(ctx context.Context, token string) (LinkPreview, error)
	// JoinByLink lets in someone who has an account, unless they were taken out
	// of the team. It uses nothing of the link for whoever is in it already.
	JoinByLink(ctx context.Context, visitor Visitor, token string) (Team, error)
	// SignUpByLink sends an invitation to an address, which proves whose it is.
	// The answer does not tell whether the address has an account.
	SignUpByLink(ctx context.Context, input LinkSignup) error
	// Received returns the invitations for the confirmed email of someone.
	Received(ctx context.Context, visitor Visitor) ([]Received, error)
	// Answer accepts or declines one of them.
	Answer(ctx context.Context, visitor Visitor, id identity.InvitationID, accept bool) (Team, error)
	// Settle counts the email invitation that someone who is in the team
	// accepted, if there is one. Safe to repeat.
	Settle(ctx context.Context, tenant identity.TenantID, user identity.UserID) error
}

// Recruitment brings people into a team in the identity provider.
type Recruitment interface {
	// Recruit returns the pending invitation of the email when there is one,
	// and Conflict for someone who is in the team.
	Recruit(ctx context.Context, tenant identity.TenantID, email, role string) (Invited, error)
	// Reissue gives a pending invitation another token and more time.
	Reissue(ctx context.Context, tenant identity.TenantID, id string) (Invited, error)
	// Revoke does nothing to an invitation that was accepted or is gone.
	Revoke(ctx context.Context, tenant identity.TenantID, id string) error
	// RevokeFor ends the pending invitation of an email, whoever made it.
	RevokeFor(ctx context.Context, tenant identity.TenantID, email string) error
	// AcceptedBy returns who accepted an invitation, zero while nobody has.
	AcceptedBy(ctx context.Context, tenant identity.TenantID, id string) (identity.UserID, error)
	// Enlist makes someone with an account a member. Safe to repeat.
	Enlist(ctx context.Context, tenant identity.TenantID, user identity.UserID) error
	// Email returns the address of an account, empty until it is confirmed.
	Email(ctx context.Context, user identity.UserID) (string, error)
	// SendsEmail reports whether an invitation reaches its address by itself.
	SendsEmail(ctx context.Context) (bool, error)
}

// Invitations bring new people to the team, as plain members or as guests, for a
// room that invites them.
type Invitations interface {
	// Invite returns the pending invitation of the email when there is one. It is
	// Conflict for someone who is in the team, or was invited as something else.
	Invite(ctx context.Context, tenant identity.TenantID, email string, guest bool) (Invited, error)
	// Reissue gives a pending invitation another token and more time. The token
	// before stops working.
	Reissue(ctx context.Context, tenant identity.TenantID, id string) (Invited, error)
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
