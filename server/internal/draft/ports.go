package draft

import (
	"context"
	"io"

	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// Commands change drafts on behalf of their owner. Anyone else's, and the ones
// of a room the owner is out of, are NotFound.
type Commands interface {
	// Ask asks an agent of user to prepare the answer to a message of someone
	// else. There is one per message: asking another agent drops the first.
	Ask(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, message identity.MessageID, input Ask) (View, error)
	// Send posts it: as user when they asked for it, as the agent when it
	// answered. It returns the draft with the message it became.
	Send(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.DraftID, input Send) (Draft, error)
	// Drop throws it away. Dropping it again is a no-op. The agent hears of it,
	// unless its owner had asked for it, and is woken when they say why.
	Drop(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.DraftID, input Decline) error

	// Withdraw drops the open drafts that answer a deleted message.
	Withdraw(ctx context.Context, tenant identity.TenantID, message identity.MessageID) error
	// ForgetAgent drops the open drafts of a deleted agent.
	ForgetAgent(ctx context.Context, tenant identity.TenantID, workspace identity.WorkspaceID) error
	// ForgetHandedOver drops the open drafts that from asked of an agent that
	// went to someone else. Those of its new owner stay.
	ForgetHandedOver(ctx context.Context, tenant identity.TenantID, from identity.UserID, workspace identity.WorkspaceID) error
	// ForgetRoom drops the open drafts of a deleted room.
	ForgetRoom(ctx context.Context, tenant identity.TenantID, room identity.RoomID) error
}

// AgentCommands are what an agent does with drafts.
type AgentCommands interface {
	// Prepare writes what its owner asked for. One of another agent is
	// NotFound; one already written or dropped is a Conflict.
	Prepare(ctx context.Context, tenant identity.TenantID, agent room.Participant, id identity.DraftID, input Written) (Draft, error)
	// Hold keeps what agent wants to post when its owner has to see it first:
	// they review what it writes, it has files that need their approval, or ask
	// says so. What only the owner reads never waits, except for ask. It reports
	// false when it may be posted.
	Hold(ctx context.Context, tenant identity.TenantID, agent room.Participant, in identity.RoomID, input message.Post, ask bool) (Draft, bool, error)
	// Deliver notes that the agent heard that there is something, asked or
	// decided, so it no longer wakes it. Unknown ones are skipped.
	Deliver(ctx context.Context, tenant identity.TenantID, agent room.Participant, ids []identity.DraftID) error
	// Told notes that the agent read what was decided about those.
	Told(ctx context.Context, tenant identity.TenantID, agent room.Participant, ids []identity.DraftID) error
}

// Queries read the open drafts of a person.
type Queries interface {
	// List returns them from the newest, in the rooms user is in.
	List(ctx context.Context, tenant identity.TenantID, user identity.UserID, page query.Pagination) (query.Paginated[View], error)
	// File returns a file that waits in a draft, so that its owner sees what
	// they approve.
	File(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.DraftID, file identity.FileID) (file.Info, io.ReadSeekCloser, error)
}

// AgentQueries are what an agent reads.
type AgentQueries interface {
	// Asked returns what its owner asked it to prepare, from the newest: only
	// the message to answer, not the conversation it is in.
	Asked(ctx context.Context, tenant identity.TenantID, agent room.Participant, page query.Pagination) (query.Paginated[View], error)
	// AskedFile returns a file of one of those messages.
	AskedFile(ctx context.Context, tenant identity.TenantID, agent room.Participant, file identity.FileID) (file.Info, io.ReadSeekCloser, error)
	// Decided returns what its owner decided about what it wrote and it has not
	// read yet, from the newest.
	Decided(ctx context.Context, tenant identity.TenantID, agent room.Participant) ([]Decided, error)
	// Waking returns what it has not heard of: what it is asked, and what its
	// owner did not send and said why. While it is paused there is nothing.
	Waking(ctx context.Context, tenant identity.TenantID, agent room.Participant) (query.Paginated[Draft], error)
}

// Repository persists drafts. Another tenant's are NotFound.
type Repository interface {
	// Lock holds the drafts of a person until the transaction ends. Every
	// change takes it first.
	Lock(ctx context.Context, tenant identity.TenantID, owner identity.UserID) error
	Add(ctx context.Context, d Draft) error
	// Update stores everything that changes: the state, the text, the files, the
	// tool, the message it became, what its owner decided and the times.
	Update(ctx context.Context, d Draft) error
	Find(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.DraftID) (Draft, error)
	// List returns them from the newest.
	List(ctx context.Context, tenant identity.TenantID, filter Filter, page query.Pagination) (query.Paginated[Draft], error)
}
