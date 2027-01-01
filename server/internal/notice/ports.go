package notice

import (
	"context"
	"io"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/setting"
)

// Commands change who sends notices to a room. Only who manages the room may.
type Commands interface {
	// Create returns the secret, which cannot be read again. The route of an app
	// is for administrators of the team, who also have to manage the room.
	Create(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, input Create) (Issued, error)
	// Change changes how a source with a recipe is read.
	Change(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, id identity.NoticeSourceID, input Change) error
	// Remove closes the address of a source. What it said stays. An app is
	// Forbidden: only Administration takes it out.
	Remove(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, id identity.NoticeSourceID) error
	// Receive posts a notice sent to the address with that secret. It is
	// ErrUnknown for one that nobody has, and Forbidden when who let the source
	// in may no longer write in the room.
	Receive(ctx context.Context, secret string, input Send) error
	// ForgetThread is for a deleted message: what comes next in the thread it
	// began, begins another.
	ForgetThread(ctx context.Context, tenant identity.TenantID, message identity.MessageID) error
	// Adopt puts user in charge of a source, in place of who let it in.
	Adopt(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, id identity.NoticeSourceID) error
	// Queue leaves a posted message for the app that sends it outside, if it
	// goes there. Safe to repeat.
	Queue(ctx context.Context, tenant identity.TenantID, message identity.MessageID) error
	// LinkAgent gives an agent the messages of a source and, of an app, the tools
	// in grants. The agent is user's own, and in the room, which user manages.
	LinkAgent(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, id identity.NoticeSourceID, agent identity.WorkspaceID, grants Grants) error
	// UnlinkAgent takes it all away: who manages the room may, and its owner.
	UnlinkAgent(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, id identity.NoticeSourceID, agent identity.WorkspaceID) error
	// AgentLeft is for an agent that is no longer in a room.
	AgentLeft(ctx context.Context, tenant identity.TenantID, in identity.RoomID, agent identity.WorkspaceID) error
	// AgentHandedOver takes from an agent what its former owner gave it.
	AgentHandedOver(ctx context.Context, tenant identity.TenantID, from identity.UserID, agent identity.WorkspaceID) error
	// Decide is the answer of user to a call of their agent. When they approve it
	// waits for what the app does, and tells the agent in the room. When not, the
	// agent finds it in its inbox, and is woken if they say why. After DecideIn it
	// is a Conflict.
	Decide(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.ConnectorCallID, input Decision) (CallView, error)
}

// Administration is for an administrator of the team, whatever room a source is
// in. It opens no room to them.
type Administration interface {
	// Everywhere returns every source of the team, from the newest.
	Everywhere(ctx context.Context, tenant identity.TenantID, admin identity.UserID, page query.Pagination) (query.Paginated[Placed], error)
	// MoveTo takes a source to another room, which admin manages, and puts admin
	// in charge. Its key and its account stay. What was said stays where it is:
	// its threads go on there without the source, which begins others, and the
	// agents that heard it no longer do. It is Forbidden from a private room that
	// admin is not in, or they would read what comes for it.
	MoveTo(ctx context.Context, tenant identity.TenantID, admin identity.UserID, id identity.NoticeSourceID, to identity.RoomID) error
	// TakeOut is Commands.Remove for any source.
	TakeOut(ctx context.Context, tenant identity.TenantID, admin identity.UserID, id identity.NoticeSourceID) error
	// WantPairing asks an app for a code to link it, and returns the one there
	// is. It is wanted for WantedFor, so who looks at it asks again.
	WantPairing(ctx context.Context, tenant identity.TenantID, admin identity.UserID, id identity.NoticeSourceID) (PairingView, error)
	// Configured returns the settings of an app, and Configure changes the ones in
	// values: nil goes back to the default. Both are Forbidden for one in a private
	// room that admin is not in: they say what comes for it, and may change where
	// it goes.
	Configured(ctx context.Context, tenant identity.TenantID, admin identity.UserID, id identity.NoticeSourceID) (ConfigurationView, error)
	Configure(ctx context.Context, tenant identity.TenantID, admin identity.UserID, id identity.NoticeSourceID, values map[string]*string) (ConfigurationView, error)
}

// Programs is for the domain that runs the code of apps on the machines of the
// team.
type Programs interface {
	// Administered returns an app that user may configure: an administrator, by
	// the rule of Administration.Configured. It is NotFound to anyone else.
	Administered(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.NoticeSourceID) (Source, error)
	// Apps returns the ones there are.
	Apps(ctx context.Context, tenant identity.TenantID, ids []identity.NoticeSourceID) ([]Source, error)
	// In returns the apps of a room, from the newest. It checks nobody.
	In(ctx context.Context, tenant identity.TenantID, in identity.RoomID) ([]Source, error)
	// Rekey gives an app another key. The one it had stops working.
	Rekey(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID) (Issued, error)
	// Unkey leaves an app without a key, if the one it has is still that one.
	Unkey(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID, key identity.WorkspaceKeyID) error
}

// AgentTools are the tools of the apps, for the agents linked to them. What an
// agent may use is decided on each call, whatever it was shown.
type AgentTools interface {
	// Offered returns the tools an agent has in the conversation of those
	// messages; all of them, wherever they may be used, without any. With
	// trusted, those for the team are also there with someone outside.
	Offered(ctx context.Context, tenant identity.TenantID, agent room.Participant, messages []identity.MessageID, trusted bool) ([]Offered, error)
	// UseTool asks an app for something and waits for what it does. It is
	// ErrNoTool for a tool the agent does not have there.
	UseTool(ctx context.Context, tenant identity.TenantID, agent room.Participant, input Ask) (Used, error)
	// Decided returns the calls that its owner refused, or did not decide in
	// time, and it has not read about.
	Decided(ctx context.Context, tenant identity.TenantID, agent room.Participant) ([]CallView, error)
	// Heard notes that the agent was told that there is something in those, or,
	// with read, what it is.
	Heard(ctx context.Context, tenant identity.TenantID, agent room.Participant, ids []identity.ConnectorCallID, read bool) error
}

// Connector is what an app uses. It always calls: Ahoy never calls it.
type Connector interface {
	// Authenticate returns whose key it is, or ErrInvalidKey.
	Authenticate(ctx context.Context, key string) (Source, error)
	// Say posts a message that the app brings. It is ErrNobody, to be tried
	// again, when who answers for the app may not write in the room now.
	Say(ctx context.Context, app Source, input Incoming) (identity.MessageID, error)
	StartFile(ctx context.Context, app Source, input file.Upload) (file.File, error)
	AppendFile(ctx context.Context, app Source, id identity.FileID, input file.Part) (file.File, error)
	// Outbox returns what has to be done as soon as there is something, or
	// nothing once the time is up. Messages come in each thread one at a time, in
	// order, and again if they are not settled in TakenFor. A call comes once.
	Outbox(ctx context.Context, app Source, upTo time.Duration) (Work, error)
	// Declare says what tools the app has, in place of the ones before.
	Declare(ctx context.Context, app Source, tools Tools) error
	// Answer says what became of a call. Later than AnswerIn it is a Conflict:
	// the agent was already told that nobody knows.
	Answer(ctx context.Context, app Source, id identity.ConnectorCallID, input Outcome) error
	// Settle says what became of a message. Safe to repeat; something else than
	// what was said before is a Conflict.
	Settle(ctx context.Context, app Source, id identity.MessageID, input message.Delivered) error
	// Pair says how the app is with the account it has to be linked to, and
	// returns whether someone waits for a code.
	Pair(ctx context.Context, app Source, input Pair) (bool, error)
	// PairingWanted returns as soon as someone waits for a code, or false once
	// the time is up.
	PairingWanted(ctx context.Context, app Source, upTo time.Duration) (bool, error)
	// DeclareSettings says what may be configured of the app, in place of what it
	// said before, and returns what was chosen, with its secrets.
	DeclareSettings(ctx context.Context, app Source, specs []setting.Spec) (Configuration, error)
	// Settings returns them as soon as their revision is not after, or the same
	// once the time is up. Asking after one says that the app has it.
	Settings(ctx context.Context, app Source, after int64, upTo time.Duration) (Configuration, error)
	// Complain says which values of a revision the app cannot use, and why, in
	// place of what it said before. It is a Conflict once there is another one.
	Complain(ctx context.Context, app Source, revision int64, problems map[string]string) error
	// File returns a file of a message that is in the outbox.
	File(ctx context.Context, app Source, id identity.FileID) (file.Info, io.ReadSeekCloser, error)
}

// Queries read who sends notices to a room.
type Queries interface {
	// List returns the sources from the newest, to who manages the room.
	List(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, page query.Pagination) (query.Paginated[View], error)
	// Try reads a recipe and a delivery for who manages the room. It posts nothing.
	Try(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, input Try) (Tried, error)
	// Asked returns the calls that wait for user, whose agents made them, from
	// the oldest.
	Asked(ctx context.Context, tenant identity.TenantID, user identity.UserID) ([]CallView, error)
	// Listening returns the agents that hear a source, for another domain. One
	// counts only while its owner is still the one of the link.
	Listening(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID) ([]Link, error)
}

// Repository persists sources. Another tenant's are NotFound.
type Repository interface {
	Create(ctx context.Context, source Source) error
	// Lock returns the source and holds it until the transaction ends.
	Lock(ctx context.Context, tenant identity.TenantID, in identity.RoomID, id identity.NoticeSourceID) (Source, error)
	Delete(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID) error
	Find(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID) (Source, error)
	FindByHash(ctx context.Context, tenant identity.TenantID, hash []byte) (Source, error)
	// FindMany skips the ones it does not have.
	FindMany(ctx context.Context, tenant identity.TenantID, ids []identity.NoticeSourceID) ([]Source, error)
	// SetKey stores the hash and the hint of a source.
	SetKey(ctx context.Context, source Source) error
	// Use writes down that the source was used, and returns how many times it
	// was in that minute of the clock.
	Use(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID, at time.Time) (int, error)
	List(ctx context.Context, tenant identity.TenantID, in identity.RoomID, page query.Pagination) (query.Paginated[Source], error)
	// ListAll is List for every room.
	ListAll(ctx context.Context, tenant identity.TenantID, page query.Pagination) (query.Paginated[Source], error)
	// Relocate stores the room of a source and who answers for it, and forgets
	// its threads and its agents.
	Relocate(ctx context.Context, source Source) error

	// Reserve returns the thread of that source and name, which is t if there
	// was none. It is NotFound when the source is not in the room of t.
	Reserve(ctx context.Context, t Thread) (Thread, error)
	// Reopen leaves t in place of one whose opener was was, and began nothing. It
	// changes nothing if that is no longer so.
	Reopen(ctx context.Context, t Thread, was string) error
	// Began writes down the message of t, if its opener is still the same.
	Began(ctx context.Context, t Thread) error
	// ForgetThread forgets the thread that a message began, if any.
	ForgetThread(ctx context.Context, tenant identity.TenantID, message identity.MessageID) error
	// FindThread returns the thread that a message began.
	FindThread(ctx context.Context, tenant identity.TenantID, message identity.MessageID) (Thread, error)
	// UseThread is Use for a thread; zero for one that has not begun.
	UseThread(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID, name string, at time.Time) (int, error)

	// Update stores who answers for the source, and its tools.
	Update(ctx context.Context, source Source) error
	// Seen writes down that an app asked for what to send.
	Seen(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID, at time.Time) error
	// Pairing returns what is known of the account of a source; nothing, with no
	// state, for one that never spoke of it.
	Pairing(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID) (Pairing, error)
	// SavePairing stores what a source says, and leaves until when it is wanted.
	SavePairing(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID, p Pairing) error
	// WantPairing and SeePairing change nothing for one that never spoke of it.
	WantPairing(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID, until time.Time) error
	SeePairing(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID, at time.Time) error
	// Configuration returns the settings of a source; without a revision, for one
	// that never declared any.
	Configuration(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID) (Configuration, error)
	// SaveConfiguration stores them, and leaves what SeeConfiguration writes.
	SaveConfiguration(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID, c Configuration) error
	// SeeConfiguration writes down that the source asked for its settings at a
	// moment, and that it has that revision if it is still the current one.
	SeeConfiguration(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID, revision int64, at time.Time) error
	// Queue adds something to send, once.
	Queue(ctx context.Context, item Outbound) error
	// Take returns the first of each thread that nobody has at a moment, and
	// holds them until another one.
	Take(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID, at, until time.Time, limit int) ([]Outbound, error)
	// Waiting returns everything a source has not sent, in order.
	Waiting(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID) ([]Outbound, error)
	// Settle takes a message out of what is to be sent.
	Settle(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID, message identity.MessageID) error

	// Link stores what an agent has of a source, in place of what it had.
	Link(ctx context.Context, link Link) error
	Unlink(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID, agent identity.WorkspaceID) error
	// UnlinkRoom does it for every source of a room.
	UnlinkRoom(ctx context.Context, tenant identity.TenantID, in identity.RoomID, agent identity.WorkspaceID) error
	// UnlinkOwner does it for what that owner gave it.
	UnlinkOwner(ctx context.Context, tenant identity.TenantID, owner identity.UserID, agent identity.WorkspaceID) error
	Links(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID) ([]Link, error)
	// LinkedTo returns what an agent has, from the oldest source.
	LinkedTo(ctx context.Context, tenant identity.TenantID, agent identity.WorkspaceID) ([]Linked, error)

	// Ask stores a call, or returns the one that the agent made with that key.
	Ask(ctx context.Context, call Call) (Call, error)
	FindCall(ctx context.Context, tenant identity.TenantID, id identity.ConnectorCallID) (Call, error)
	// Move stores the state, the result and what to tell of a call if it is still in from, and
	// reports whether it was.
	Move(ctx context.Context, call Call, from CallState) (bool, error)
	// TakeCalls gives a source, once, the calls that are queued after since.
	TakeCalls(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID, at, since time.Time, limit int) ([]Call, error)
	// CallsAsked returns up to limit calls that wait for that owner, from the
	// newest.
	CallsAsked(ctx context.Context, tenant identity.TenantID, owner identity.UserID, limit int) ([]Call, error)
	// ExpireCalls ends the calls that wait for an owner since before a moment.
	// Their agents hear of it when they read their inbox.
	ExpireCalls(ctx context.Context, tenant identity.TenantID, before, at time.Time) error
	// CallsToTell returns up to limit calls that the agent has to hear of, from
	// the newest.
	CallsToTell(ctx context.Context, tenant identity.TenantID, agent room.Participant, limit int) ([]Call, error)
	// TellCalls changes what is left to tell of those of the agent. One that it
	// heard of already stays so.
	TellCalls(ctx context.Context, tenant identity.TenantID, agent room.Participant, ids []identity.ConnectorCallID, tell Tell) error
}
