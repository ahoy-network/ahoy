package message

import (
	"context"
	"io"

	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// Commands change conversations on behalf of who, a person or an agent in the
// room. Someone outside gets NotFound for a private room, and Forbidden for
// one they can see.
type Commands interface {
	Post(ctx context.Context, tenant identity.TenantID, who room.Participant, in identity.RoomID, input Post) (View, error)
	Edit(ctx context.Context, tenant identity.TenantID, who room.Participant, in identity.RoomID, id identity.MessageID, input Edit) (View, error)
	// Delete erases the text and leaves the place. Deleting again is a no-op.
	Delete(ctx context.Context, tenant identity.TenantID, who room.Participant, in identity.RoomID, id identity.MessageID) error
	// MarkRead records that user has read up to a position. It never goes back.
	MarkRead(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, input Read) error
	// ReadActivity records that user has seen every thread and every mention there is.
	ReadActivity(ctx context.Context, tenant identity.TenantID, user identity.UserID) error
	// Delivered is for the domain that takes messages outside: what became of
	// one. Only the first time counts, and a message that is gone is ignored.
	Delivered(ctx context.Context, tenant identity.TenantID, in identity.RoomID, id identity.MessageID, input Delivered) error
}

// Queries read conversations. Only members do: seeing a room of the team is
// not reading it.
type Queries interface {
	Get(ctx context.Context, tenant identity.TenantID, who room.Participant, in identity.RoomID, id identity.MessageID) (View, error)
	// Sent returns who's message with that client key, for another domain. It is
	// NotFound if they posted none.
	Sent(ctx context.Context, tenant identity.TenantID, who room.Participant, in identity.RoomID, key string) (Message, error)
	// List returns messages from the oldest; More tells there are older ones.
	List(ctx context.Context, tenant identity.TenantID, who room.Participant, in identity.RoomID, r Range) (Page, error)
	// Changes returns the messages, in threads or not, added or changed after
	// rev, in the order they changed. More tells to ask again from Page.Rev.
	Changes(ctx context.Context, tenant identity.TenantID, who room.Participant, in identity.RoomID, after int64, limit int) (Page, error)
	// Unread returns the rooms where user has something to read. What was said
	// before they joined, or by themselves, does not count.
	Unread(ctx context.Context, tenant identity.TenantID, user identity.UserID) ([]Unread, error)
	// Latest returns the last thing said in each direct message of user, in a
	// thread or not, from the newest. Those between agents are Exchanges.
	Latest(ctx context.Context, tenant identity.TenantID, user identity.UserID) ([]Reply, error)
	// HasRead reports whether user has read a message.
	HasRead(ctx context.Context, user identity.UserID, m Message) (bool, error)
	// Activity returns the threads of user and what calls them, from the newest.
	// A mention in a thread only comes when asked for mentions, because the
	// thread is there already. Threads between agents are Exchanges.
	Activity(ctx context.Context, tenant identity.TenantID, user identity.UserID, kind ActivityKind, page query.Pagination) (ActivityPage, error)
	// Exchanges returns what agents said to each other in user's conversations,
	// from the newest.
	Exchanges(ctx context.Context, tenant identity.TenantID, user identity.UserID, with ExchangesWith, page query.Pagination) (Exchanges, error)
	// Answering returns what a message of agent would answer: the last thing
	// that someone other than its owner said in the thread or the direct message
	// it goes to or, in a room, said to it. It reports false when it answers
	// nobody, as when it starts a conversation; Thread still says where it goes.
	Answering(ctx context.Context, tenant identity.TenantID, agent room.Participant, in identity.RoomID, input Post) (Answer, bool, error)
	// File returns a file of a message to whoever may read the message. To
	// anyone else it is NotFound.
	File(ctx context.Context, tenant identity.TenantID, who room.Participant, id identity.FileID) (file.Info, io.ReadSeekCloser, error)
	// Thumbnail is File, small when it is an image that has a smaller copy.
	Thumbnail(ctx context.Context, tenant identity.TenantID, who room.Participant, id identity.FileID) (file.Info, io.ReadSeekCloser, error)
	// GetMany is for other domains, which answer for who may see the result.
	// It skips the ones it does not have.
	GetMany(ctx context.Context, tenant identity.TenantID, ids []identity.MessageID) ([]Message, error)
	// Outsiders is for other domains too; see Repository.
	Outsiders(ctx context.Context, tenant identity.TenantID, thread identity.MessageID) ([]Outsider, error)
	// TookPart is for other domains too; see Repository.
	TookPart(ctx context.Context, m Message, agents []identity.WorkspaceID) ([]identity.WorkspaceID, error)
}

// Repository persists conversations. Another tenant's are NotFound.
type Repository interface {
	// Lock returns the counters, creating them the first time, and holds them
	// until the transaction ends. Every change takes it first: positions and
	// revisions then have no gaps, and are visible in order.
	Lock(ctx context.Context, tenant identity.TenantID, in identity.RoomID) (Stream, error)
	// Stream is Lock without holding; zero counters where nobody has spoken.
	Stream(ctx context.Context, tenant identity.TenantID, in identity.RoomID) (Stream, error)
	UpdateStream(ctx context.Context, s Stream) error

	// Add returns Conflict when one of its files is in another message.
	Add(ctx context.Context, m Message) error
	// Update stores what can change: body, mentions, revision, replies and
	// times. A deleted message loses its files.
	Update(ctx context.Context, m Message) error
	Find(ctx context.Context, tenant identity.TenantID, in identity.RoomID, id identity.MessageID) (Message, error)
	// FindMany returns messages of any room, skipping the ones it does not have.
	FindMany(ctx context.Context, tenant identity.TenantID, ids []identity.MessageID) ([]Message, error)
	// FindByFile returns the message that has the file.
	FindByFile(ctx context.Context, tenant identity.TenantID, file identity.FileID) (Message, error)
	// FindByKey returns who's message with that client key.
	FindByKey(ctx context.Context, tenant identity.TenantID, in identity.RoomID, who room.Participant, key string) (Message, error)
	// List returns up to r.Limit messages from the oldest, and whether there
	// are older ones.
	List(ctx context.Context, tenant identity.TenantID, in identity.RoomID, r Range) ([]Message, bool, error)
	// TookPart returns the ones among agents that, before m, wrote in its thread
	// or were mentioned there. The message that started it counts; a deleted one
	// does not.
	TookPart(ctx context.Context, m Message, agents []identity.WorkspaceID) ([]identity.WorkspaceID, error)
	// Outsiders returns, once each, who wrote in a thread from outside of Ahoy
	// and is not of the team. What they said may be deleted.
	Outsiders(ctx context.Context, tenant identity.TenantID, thread identity.MessageID) ([]Outsider, error)
	// Changes returns up to limit messages by revision, and whether there are
	// more.
	Changes(ctx context.Context, tenant identity.TenantID, in identity.RoomID, after int64, limit int) ([]Message, bool, error)

	// Exchanges returns the ones of those rooms from the newest, as reader has
	// read them, and whether there are more.
	Exchanges(ctx context.Context, tenant identity.TenantID, reader identity.UserID, rooms []identity.RoomID, page query.Pagination) ([]Exchange, bool, error)

	// MarkRead keeps the furthest position, never past the last message. A
	// thread that is not in the room is ignored.
	MarkRead(ctx context.Context, tenant identity.TenantID, in identity.RoomID, user identity.UserID, read Read) error
	// MarkActivityRead reads every thread and mention of those rooms to the end.
	MarkActivityRead(ctx context.Context, tenant identity.TenantID, rooms []identity.RoomID, user identity.UserID) error
	// ReadUpTo is zero for someone who never read the thread or, without one,
	// what is outside of them.
	ReadUpTo(ctx context.Context, tenant identity.TenantID, in identity.RoomID, user identity.UserID, thread identity.MessageID) (int64, error)
	// Activity returns the messages of those rooms that began a thread of user,
	// each when it had its last reply, and those that call them, from the newest,
	// and whether there are more.
	Activity(ctx context.Context, tenant identity.TenantID, user identity.UserID, rooms []Membership, kind ActivityKind, page query.Pagination) ([]Activity, bool, error)
	// SumUp skips the threads where nothing is left, and those of other rooms.
	SumUp(ctx context.Context, tenant identity.TenantID, user identity.UserID, rooms []Membership, roots []identity.MessageID) ([]ThreadSum, error)
	// Latest returns the last message of each of those rooms, from the newest. It
	// skips the deleted ones, and the rooms where nothing is left.
	Latest(ctx context.Context, tenant identity.TenantID, rooms []identity.RoomID) ([]Message, error)
	// Unread skips the rooms with nothing to read.
	Unread(ctx context.Context, tenant identity.TenantID, user identity.UserID, rooms []Membership) ([]Unread, error)
}
