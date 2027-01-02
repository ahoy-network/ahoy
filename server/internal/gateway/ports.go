package gateway

import (
	"context"
	"io"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/agentsession"
	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/botturn"
	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/draft"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/inbox"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/sessionview"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

// Commands are what an agent changes. Each one asks the owner's standing in
// the team first: an owner who left or lost the permission stops the agent on
// its next call. An answer that cannot be had is a refusal.
type Commands interface {
	// Open is the start of a session: with a key it takes the key's workspace,
	// in place of the session that was there. With an account it takes nothing.
	Open(ctx context.Context, c Connection) error
	// CreateWorkspace adds a workspace to the owner's, in the server with that
	// address. It may be empty when there is only one. Only an account does, and
	// the session stays where it is.
	CreateWorkspace(ctx context.Context, c Connection, server string, input workspace.Create) (Created, error)
	// Attach puts the session in a workspace of the owner, in place of the
	// session that was there. A key takes no other than its own.
	Attach(ctx context.Context, c Connection, pick Pick) (Attachment, error)
	// Detach takes the session out of its workspace, and tells which one it
	// was. It reports false when the session was in none.
	Detach(ctx context.Context, c Connection) (workspace.Workspace, bool, error)
	// Close is the end of a session, which leaves its workspace.
	Close(ctx context.Context, c Connection) error
	// Speaker returns the agent the session speaks as now, and notes that the
	// session is alive. It reports false when the session is in no workspace,
	// as after another one took its place.
	Speaker(ctx context.Context, c Connection) (Agent, bool, error)
	// Wait returns what has to wake the agent of the session as soon as there
	// is something, and nothing when the time is up or the server is stopping.
	// It notes that the session is alive. One in no workspace waits too: it may
	// be attached meanwhile.
	Wait(ctx context.Context, c Connection, upTo time.Duration) (Waking, error)
	// FromOwner returns the oldest of those items that the owner of the agent
	// wrote to it in the direct message of the two, for their program to put it
	// in the session as they wrote it. It is nil when there is none, and always
	// for a session that is not of a machine.
	FromOwner(ctx context.Context, c Connection, items []identity.InboxItemID) (*inbox.View, error)
	// Answer says in Ahoy how the agent answered in its session to what
	// FromOwner gave, and closes the item. Saying it again changes nothing.
	Answer(ctx context.Context, c Connection, input Answer) error
	// Woken notes that the agent of the session was told of those things, so
	// they do not wake it again. A session in no workspace changes nothing.
	Woken(ctx context.Context, c Connection, heard Heard) error
	// Report notes what the agent of the session is doing, and tells whoever
	// may see the workspace that it changed. A session in no workspace changes
	// nothing.
	Report(ctx context.Context, c Connection, told agentsession.Told) error
	// Watched returns what the owner wants to see of the session, as soon as it is
	// not have, and what it is when the time is up or the server is stopping.
	Watched(ctx context.Context, c Connection, have identity.SessionViewID, upTo time.Duration) (sessionview.Wanted, error)
	// Show passes what there is to see of the session to its owner. It is a
	// Conflict when they are not looking any more.
	Show(ctx context.Context, c Connection, update sessionview.Update) error
	// Kit returns the tools that a bot was given, with their access, as soon as
	// their mark is not have, and what they are when the time is up or the server
	// is stopping. Only the key of a bot gets them. ruled is that its program
	// applies the rules they come with.
	Kit(ctx context.Context, c Connection, have string, ruled bool, upTo time.Duration) (bottool.Kit, error)
	// Tried notes how it went to the bot with one of them.
	Tried(ctx context.Context, c Connection, report bottool.Report) error
	// AskTool leaves something for the owner of the bot to decide, about a message
	// it can read. StartTool and EndTool are those of bottool.Commands.
	AskTool(ctx context.Context, c Connection, ask bottool.Ask) error
	StartTool(ctx context.Context, c Connection, id identity.BotToolCallID) error
	EndTool(ctx context.Context, c Connection, id identity.BotToolCallID) error
	// Turn returns whose turn it is in the environment of a bot, as soon as its
	// mark is not have, and what it is when the time is up or the server is
	// stopping. Run is the process that asks.
	Turn(ctx context.Context, c Connection, run botturn.Run, have string, upTo time.Duration) (botturn.Standing, error)
	// StoppedTurn, AskTurn and HeardTurn are those of botturn.Commands. What a bot
	// asks for is about a message it can read.
	StoppedTurn(ctx context.Context, c Connection, run botturn.Run) error
	AskTurn(ctx context.Context, c Connection, ask botturn.NewAsk) error
	HeardTurn(ctx context.Context, c Connection, id identity.BotAskID) error
	// Deliver notes that the agent read those things by itself.
	Deliver(ctx context.Context, agent Agent, heard Heard) error
	// Told notes that the agent read what was decided.
	Told(ctx context.Context, agent Agent, decided Decided) error
	// Send opens the direct message with who it is for when there is none. An
	// answer of an agent whose owner reviews them waits for the owner.
	Send(ctx context.Context, agent Agent, input Send) (Sent, error)
	// UseTool uses a tool of a connector. It is NotFound for one that the agent
	// does not have in that conversation.
	UseTool(ctx context.Context, agent Agent, input notice.Ask) (Acted, error)
	// Prepare leaves the owner the answer they asked the agent for.
	Prepare(ctx context.Context, agent Agent, id identity.DraftID, body string, files []identity.FileID) error
	// StartFile announces a file the agent will send, and AppendFile adds the
	// next part. Whether its owner has to approve it is decided when it is sent.
	StartFile(ctx context.Context, agent Agent, input file.Upload) (file.File, error)
	AppendFile(ctx context.Context, agent Agent, id identity.FileID, input file.Part) (file.File, error)
	// Acknowledge closes the items one by one: one that is not the agent's is
	// reported, and the others are closed anyway.
	Acknowledge(ctx context.Context, agent Agent, items []identity.InboxItemID) (Closed, error)
	// UpdateContext returns Conflict, with the current version and text in its
	// details, when Base is not the current version. In a room that requires
	// approval it leaves a proposal and the section stays as it is.
	UpdateContext(ctx context.Context, agent Agent, input Write) (contextdoc.Saved, error)
}

// Queries are what an agent reads. What it cannot see is NotFound.
type Queries interface {
	Whoami(ctx context.Context, agent Agent) (Identity, error)
	// Account returns the person behind a session and the workspaces it may take.
	Account(ctx context.Context, c Connection, page query.Pagination) ([]Server, error)
	Contacts(ctx context.Context, agent Agent, page query.Pagination) (Contacts, error)
	// Tools returns the ones of connectors that the agent has in the conversation
	// of those messages; all of them without any.
	Tools(ctx context.Context, agent Agent, messages []identity.MessageID) ([]notice.Offered, error)
	// Inbox returns what was sent to the agent, from the newest. State is
	// pending, the default, or acked.
	Inbox(ctx context.Context, agent Agent, state inbox.State, page query.Pagination) (query.Paginated[inbox.View], error)
	// Asked returns what the owner asked the agent to prepare, from the newest.
	Asked(ctx context.Context, agent Agent, page query.Pagination) (query.Paginated[draft.View], error)
	// Decided returns what the owner did with what waited for them, until the
	// agent is told.
	Decided(ctx context.Context, agent Agent) (Decided, error)
	// File returns a file of a message the agent may read, or of one its owner
	// asked it about, to read it from there on.
	File(ctx context.Context, agent Agent, id identity.FileID, from int64) (file.Info, io.ReadSeekCloser, error)
	// History returns the last messages before a position, oldest first.
	History(ctx context.Context, agent Agent, in identity.RoomID, r Range) (message.Page, error)
	// Thread returns a message, or the root of the thread it is in, with replies.
	Thread(ctx context.Context, agent Agent, in identity.RoomID, id identity.MessageID, r Range) (Thread, error)
	// Context returns the shared document of a room.
	Context(ctx context.Context, agent Agent, in identity.RoomID) (Context, error)
}
