package inbox

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
)

// Commands change inboxes. The first ones follow what happens in rooms: they
// read how things are now, so repeating one or running them out of order
// changes nothing.
type Commands interface {
	// Receive puts a message in the inbox of the agents it is for.
	Receive(ctx context.Context, tenant identity.TenantID, message identity.MessageID) error
	// ReceiveEdit does it only for the agents the message mentions. What was
	// approved with another text waits for approval again.
	ReceiveEdit(ctx context.Context, tenant identity.TenantID, message identity.MessageID) error
	// Withdraw takes a deleted message out of every inbox.
	Withdraw(ctx context.Context, tenant identity.TenantID, room identity.RoomID, message identity.MessageID) error
	// Leave empties what an agent was sent in a room it is no longer in.
	Leave(ctx context.Context, tenant identity.TenantID, room identity.RoomID, workspace identity.WorkspaceID) error
	// Follow gives what an agent was sent in a room to the owner it has there
	// now, which may have changed. Nothing changes when it is not in the room.
	Follow(ctx context.Context, tenant identity.TenantID, room identity.RoomID, workspace identity.WorkspaceID) error

	// Act is for the owner of the agent. For anyone else, or once they are out
	// of the room, the item is NotFound.
	Act(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.InboxItemID, decision Decision) (View, error)
}

// AgentCommands are what an agent does with its own inbox.
type AgentCommands interface {
	// Acknowledge closes an item that is waiting for the agent. One of another
	// agent, one that waits for approval or was denied, or one whose owner is
	// out of the room is NotFound. Closing it again changes nothing.
	Acknowledge(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID, id identity.InboxItemID) (View, error)
	// Deliver notes that the agent heard of those items, so they no longer wake
	// it. The ones that do not have to wake it stay as they are.
	Deliver(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID, items []identity.InboxItemID) error
	// Share gives an environment of a bot the conversations that nobody has, as
	// far as it has room for them.
	Share(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID, share Share) error
}

// AgentQueries are what an agent reads from its own inbox. With a place, only
// the conversations of that environment of a bot; zero is all of them.
type AgentQueries interface {
	// ListForAgent returns what one agent of owner was sent, from the newest.
	// What waits for approval, or was denied, is the owner's business: state
	// must be pending or acked.
	ListForAgent(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID, place int, state State, page query.Pagination) (query.Paginated[View], error)
	// Waking returns what has to wake the agent and it has not heard of, from
	// the newest: the first ones, and how many there are. While the agent is
	// paused there is nothing, nor from a room whose agents do not wake now.
	Waking(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID, place int) (query.Paginated[Item], error)
	// Read returns those items of the agent with what they say, from the newest,
	// without the ones that are not the agent's to read.
	Read(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID, items []identity.InboxItemID) ([]View, error)
}

// Queries read inboxes.
type Queries interface {
	// List returns what user's agents were sent in the rooms user is in, from
	// the newest.
	List(ctx context.Context, tenant identity.TenantID, user identity.UserID, filter Filter, page query.Pagination) (query.Paginated[View], error)
	// Receipts returns what happened to a message in each agent's inbox, to
	// who wrote it: the person, or the owner of the agent. It is NotFound for
	// anyone else, for someone outside the room, and for a deleted message.
	Receipts(ctx context.Context, tenant identity.TenantID, user identity.UserID, room identity.RoomID, message identity.MessageID) ([]Receipt, error)
}

// Repository persists items. Another tenant's or owner's are NotFound.
type Repository interface {
	// Lock holds the inboxes of a room until the transaction ends. Every
	// change takes it first.
	Lock(ctx context.Context, tenant identity.TenantID, room identity.RoomID) error
	// Add reports false when the agent already has the message.
	Add(ctx context.Context, item Item) (bool, error)
	// Update stores state, hold, who decided, version, and the times of the
	// update and the delivery.
	Update(ctx context.Context, item Item) error
	Find(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.InboxItemID) (Item, error)
	// OfMessage returns a message's items in every inbox, whoever owns them.
	OfMessage(ctx context.Context, tenant identity.TenantID, room identity.RoomID, message identity.MessageID) ([]Item, error)
	// List returns items of those rooms only.
	List(ctx context.Context, tenant identity.TenantID, owner identity.UserID, rooms []identity.RoomID, filter Filter, page query.Pagination) (query.Paginated[Item], error)
	// DeleteMessage and DeleteAgent return what they deleted.
	DeleteMessage(ctx context.Context, tenant identity.TenantID, room identity.RoomID, message identity.MessageID) ([]Item, error)
	DeleteAgent(ctx context.Context, tenant identity.TenantID, room identity.RoomID, workspace identity.WorkspaceID) ([]Item, error)

	// LockAgent holds who has each conversation of an agent until the
	// transaction ends.
	LockAgent(ctx context.Context, tenant identity.TenantID, workspace identity.WorkspaceID) error
	// Open returns the conversations of an agent in those rooms with something
	// pending that nothing holds, from the one that waits longest.
	Open(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID, rooms []identity.RoomID) ([]Conversation, error)
	// Take gives a conversation to its place, which has not heard of anything
	// in it. DeleteAgent forgets it.
	Take(ctx context.Context, tenant identity.TenantID, workspace identity.WorkspaceID, conversation Conversation) error

	// Reassign makes owner the owner of what the agent was sent in the room.
	Reassign(ctx context.Context, tenant identity.TenantID, room identity.RoomID, workspace identity.WorkspaceID, owner identity.UserID) error
}
