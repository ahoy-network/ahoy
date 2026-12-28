package contextdoc

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// Commands change a document on behalf of who. One they cannot see, or a
// section they cannot read, is NotFound. A Base that is no longer the current
// version is a Conflict, unless the section already says the same.
type Commands interface {
	// Save writes the section or, for an agent in a room that requires approval,
	// leaves a proposal in place of the one it had there.
	Save(ctx context.Context, doc Doc, who room.Participant, section Section, input Save) (Saved, error)
	// Revert adds a version with the text of an earlier one.
	Revert(ctx context.Context, doc Doc, who room.Participant, section Section, input Revert) (View, error)
	// Approve makes a proposal the current version and returns it. Only a person
	// decides; one already decided otherwise is a Conflict.
	Approve(ctx context.Context, doc Doc, who room.Participant, id identity.ContextProposalID, input Approve) (View, error)
	Reject(ctx context.Context, doc Doc, who room.Participant, id identity.ContextProposalID) error
	// ForgetWorkspace takes away the context of a deleted workspace and
	// withdraws what its agent left waiting in rooms. Repeating it changes
	// nothing.
	ForgetWorkspace(ctx context.Context, tenant identity.TenantID, workspace identity.WorkspaceID) error
}

// Queries read documents as who sees them.
type Queries interface {
	Get(ctx context.Context, doc Doc, who room.Participant) (Document, error)
	// Versions returns them from the newest, without their text.
	Versions(ctx context.Context, doc Doc, who room.Participant, section Section, page query.Pagination) (query.Paginated[View], error)
	Version(ctx context.Context, doc Doc, who room.Participant, section Section, number int64) (View, error)
	// Proposals returns the ones that wait for a person, from the oldest.
	Proposals(ctx context.Context, doc Doc, who room.Participant, filter ProposalFilter, page query.Pagination) (query.Paginated[ProposalView], error)
	// Waiting returns the proposals of every room where the person decides,
	// from the oldest.
	Waiting(ctx context.Context, tenant identity.TenantID, user identity.UserID, page query.Pagination) (query.Paginated[Waiting], error)
}

// Repository persists versions and proposals.
type Repository interface {
	// Lock returns the current version, number 0 when there is none, and holds
	// the section until the transaction ends. NotFound when the room or
	// workspace is gone.
	Lock(ctx context.Context, doc Doc, section Section) (Version, error)
	// Add stores the version that follows the current one; Conflict if it does
	// not.
	Add(ctx context.Context, doc Doc, v Version) error
	// Current returns the last version of every section someone has written.
	Current(ctx context.Context, doc Doc) ([]Version, error)
	Find(ctx context.Context, doc Doc, section Section, number int64) (Version, error)
	// List returns versions from the newest, without their text.
	List(ctx context.Context, doc Doc, section Section, page query.Pagination) (query.Paginated[Version], error)

	// AddProposal stores one in a section that was locked before; Conflict when
	// its agent has another pending there.
	AddProposal(ctx context.Context, doc Doc, p Proposal) error
	// UpdateProposal stores what was decided. The text does not change.
	UpdateProposal(ctx context.Context, doc Doc, p Proposal) error
	FindProposal(ctx context.Context, doc Doc, id identity.ContextProposalID) (Proposal, error)
	// Proposals returns the pending ones, from the oldest.
	Proposals(ctx context.Context, doc Doc, filter ProposalFilter, page query.Pagination) (query.Paginated[Proposal], error)
	// PendingIn returns the pending ones of the rooms, from the oldest.
	PendingIn(ctx context.Context, tenant identity.TenantID, rooms []identity.RoomID, page query.Pagination) (query.Paginated[Placed], error)
	// PendingBy returns the pending ones an agent made in rooms, from the
	// oldest.
	PendingBy(ctx context.Context, tenant identity.TenantID, workspace identity.WorkspaceID) ([]Placed, error)

	// Delete takes away every section of doc, with its versions and proposals.
	Delete(ctx context.Context, doc Doc) error
}
