package gateway

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/inbox"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/query"
)

// Commands are what an agent changes. Each one asks the owner's standing in
// the team first: an owner who left or lost the permission stops the agent on
// its next call. An answer that cannot be had is a refusal.
type Commands interface {
	// Send opens the direct message with who it is for when there is none.
	Send(ctx context.Context, agent Agent, input Send) (message.View, error)
	// Acknowledge closes the items one by one: one that is not the agent's is
	// reported, and the others are closed anyway.
	Acknowledge(ctx context.Context, agent Agent, items []identity.InboxItemID) (Closed, error)
	// UpdateContext returns Conflict, with the current version and text in its
	// details, when Base is not the current version.
	UpdateContext(ctx context.Context, agent Agent, input Write) (contextdoc.View, error)
}

// Queries are what an agent reads. What it cannot see is NotFound.
type Queries interface {
	Whoami(ctx context.Context, agent Agent) (Identity, error)
	// Account returns the person behind an account and their workspaces.
	Account(ctx context.Context, account Account, page query.Pagination) (AccountIdentity, error)
	Contacts(ctx context.Context, agent Agent, page query.Pagination) (Contacts, error)
	// Inbox returns what was sent to the agent, from the newest. State is
	// pending, the default, or acked.
	Inbox(ctx context.Context, agent Agent, state inbox.State, page query.Pagination) (query.Paginated[inbox.View], error)
	// History returns the last messages before a position, oldest first.
	History(ctx context.Context, agent Agent, in identity.RoomID, r Range) (message.Page, error)
	// Thread returns a message, or the root of the thread it is in, with replies.
	Thread(ctx context.Context, agent Agent, in identity.RoomID, id identity.MessageID, r Range) (Thread, error)
	// Context returns what the agent reads of a room, or of its own workspace
	// when the room is zero.
	Context(ctx context.Context, agent Agent, in identity.RoomID) (contextdoc.Document, error)
}
