package contextdoc

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// ProposalState is where a proposal is.
type ProposalState string

// Proposal states. Only a pending one can move, and only once.
const (
	ProposalPending   ProposalState = "pending"
	ProposalApproved  ProposalState = "approved"
	ProposalRejected  ProposalState = "rejected"
	ProposalReplaced  ProposalState = "replaced"  // its agent proposed another text
	ProposalWithdrawn ProposalState = "withdrawn" // its agent was deleted
)

// Proposal is what an agent wants a section to say, in a room where a person
// has to agree. Its text never changes, so deciding about a proposal is
// deciding about one text. An agent has one pending in each section.
type Proposal struct {
	ID        identity.ContextProposalID
	Section   Section
	Base      int64 // the version it was written from
	Body      string
	Author    Author
	State     ProposalState
	Version   int64           // the one it became; zero until approved
	DecidedBy identity.UserID // zero while pending, and when replaced
	CreatedAt time.Time
	DecidedAt *time.Time
}

// Decide returns the proposal once it leaves pending, and whether it changed:
// deciding the same twice is a no-op, and changing one's mind a Conflict.
func (p Proposal) Decide(to ProposalState, by identity.UserID, at time.Time) (Proposal, bool, error) {
	if p.State == to {
		return p, false, nil
	}
	if p.State != ProposalPending {
		return p, false, errx.Conflict("this proposal is already " + string(p.State))
	}
	p.State, p.DecidedBy, p.DecidedAt = to, by, &at
	return p, true, nil
}

// ProposalView is a proposal with its author's name.
type ProposalView struct {
	Proposal
	By room.Named
}

// ProposalFilter narrows the pending proposals of a document. The zero one
// takes them all.
type ProposalFilter struct {
	Section   Section
	Workspace identity.WorkspaceID // whose agent proposed it
}

// Placed is a proposal with the room it was made in.
type Placed struct {
	Room identity.RoomID
	Proposal
}

// Waiting is a proposal that waits for the caller, with its author's name and
// its room.
type Waiting struct {
	ProposalView
	Room room.Room
}

// Saved is what came of writing in a section: its current version and, when a
// person has to agree first, the proposal that waits for it.
type Saved struct {
	View
	Proposal *ProposalView
}

// Approve is the input to accept a proposal.
type Approve struct {
	Base int64 // the version the person compared it with
}

// Validate checks the input.
func (a Approve) Validate() error { return validateBase(a.Base) }
