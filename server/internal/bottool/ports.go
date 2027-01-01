package bottool

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Commands change which tools there are and which ones a bot has.
type Commands interface {
	// Add gives the team one of those that come with Ahoy. A second one with the
	// same name is a Conflict.
	Add(ctx context.Context, tenant identity.TenantID, by identity.UserID, known string) (Tool, error)
	// Describe gives it the one of a server.json.
	Describe(ctx context.Context, tenant identity.TenantID, by identity.UserID, raw string) (Tool, error)
	// Remove takes it from the team and from every bot, with their access.
	Remove(ctx context.Context, tenant identity.TenantID, by identity.UserID, id identity.BotToolID) error

	// Connect gives a tool to a bot, or changes the access it has. Only who is in
	// charge of the bot may.
	Connect(ctx context.Context, tenant identity.TenantID, owner identity.UserID, bot identity.WorkspaceID, id identity.BotToolID, input Connect) (View, error)
	// SignIn begins to let a bot in with the account of its owner, and returns the
	// address where the browser goes. The attempt is a secret of that browser. The
	// mode is that of Connect.
	SignIn(ctx context.Context, tenant identity.TenantID, owner identity.UserID, bot identity.WorkspaceID, id identity.BotToolID, mode Mode) (Attempt, string, error)
	// Finish gives the bot the access that the browser came back with.
	Finish(ctx context.Context, attempt Attempt, back Return) error
	// Register keeps what an administrator registered in a service that does not
	// let Ahoy introduce itself.
	Register(ctx context.Context, tenant identity.TenantID, by identity.UserID, id identity.BotToolID, app App) error
	// Disconnect takes it from the bot.
	Disconnect(ctx context.Context, tenant identity.TenantID, owner identity.UserID, bot identity.WorkspaceID, id identity.BotToolID) error

	// Rule says what a bot may do with a tool it has.
	Rule(ctx context.Context, tenant identity.TenantID, owner identity.UserID, bot identity.WorkspaceID, id identity.BotToolID, input Ruling) (View, error)
	// Decide answers a request of a bot of owner. It is NotFound once it is over.
	Decide(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.BotToolCallID, decision Decision) error

	// Ask leaves something that a bot may only do if its owner says so. The same
	// again, while it waits, is the same request.
	Ask(ctx context.Context, tenant identity.TenantID, owner identity.UserID, bot identity.WorkspaceID, ask Ask) error
	// Start lets the bot do what was approved: once, so it is NotFound after that.
	Start(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID, id identity.BotToolCallID) error
	// End forgets a request, once the bot went on with what came of it.
	End(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID, id identity.BotToolCallID) error

	// Note keeps what a bot told, and says whether that is news. A report about
	// an access that is not the present one changes nothing.
	Note(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID, report Report) (bool, error)
	// ForgetBot deletes what a deleted bot had.
	ForgetBot(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID) error
	// ForgetRoom forgets what a bot asked in a room that it left.
	ForgetRoom(ctx context.Context, tenant identity.TenantID, room identity.RoomID, bot identity.WorkspaceID) error
	// ForgetKeys disconnects what a bot used with a secret that from wrote, or as
	// from, and forgets what waited for from.
	ForgetKeys(ctx context.Context, tenant identity.TenantID, from identity.UserID, bot identity.WorkspaceID) error
}

// Queries read them.
type Queries interface {
	// List returns the tools of the team, for who administers it.
	List(ctx context.Context, tenant identity.TenantID) ([]Used, error)
	// Of returns the tools of the team, for who is in charge of a bot.
	Of(ctx context.Context, tenant identity.TenantID, owner identity.UserID, bot identity.WorkspaceID) ([]View, error)
	// Preview reads a server.json, and looks for where people sign in.
	Preview(ctx context.Context, raw string) (Tool, error)
	// Kit returns what a bot has, with its secrets, and renews what is about to
	// end. The caller answers for being that bot. Without ruled, the program of the
	// bot knows no rules, and is only given what has none.
	Kit(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID, ruled bool) (Kit, error)
	// Asked returns what the bots of someone wait for them to decide, from the
	// oldest.
	Asked(ctx context.Context, tenant identity.TenantID, owner identity.UserID) ([]CallView, error)
}

// Doors are where people sign in to the tools. What fails says ErrNoSignIn or
// ErrOver when that is the reason; any other error may pass.
type Doors interface {
	// Find returns where people sign in to the tool at that address.
	Find(ctx context.Context, address string) (Realm, error)
	// Introduce registers Ahoy there, where it says it comes back to redirect.
	Introduce(ctx context.Context, r Realm, redirect string) (App, error)
	// Enter changes the code that the browser brought for an access.
	Enter(ctx context.Context, a Attempt, code, redirect string) (Grant, error)
	// Renew returns the access that takes the place of g.
	Renew(ctx context.Context, g Grant) (Grant, error)
}

// Repository persists tools and connections. Another tenant's are NotFound.
type Repository interface {
	// Lock holds the tools of a team, and what its bots have, until the
	// transaction ends.
	Lock(ctx context.Context, tenant identity.TenantID) error
	// Tools returns them by title.
	Tools(ctx context.Context, tenant identity.TenantID) ([]Tool, error)
	// Create is a Conflict when the team has one with that name.
	Create(ctx context.Context, t Tool) error
	// UpdateApp writes the app of a tool. It is NotFound when it is not there.
	UpdateApp(ctx context.Context, tenant identity.TenantID, id identity.BotToolID, app App) error
	// Delete takes its connections with it. It is NotFound when it is not there.
	Delete(ctx context.Context, tenant identity.TenantID, id identity.BotToolID) error

	// Connections returns those of a bot, from the oldest.
	Connections(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID) ([]Connection, error)
	// Bots returns which bots have each tool.
	Bots(ctx context.Context, tenant identity.TenantID) (map[identity.BotToolID][]identity.WorkspaceID, error)
	// Update writes a connection, in place of the one there was.
	Update(ctx context.Context, c Connection) error
	// Remove takes its requests with it. It is NotFound when the bot does not have
	// it.
	Remove(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID, id identity.BotToolID) error

	// CallsOf returns the requests of a bot, and CallsFor those that someone
	// decides, from the oldest.
	CallsOf(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID) ([]Call, error)
	CallsFor(ctx context.Context, tenant identity.TenantID, owner identity.UserID) ([]Call, error)
	AddCall(ctx context.Context, c Call) error
	// UpdateCall writes the state, the reason and when it was begun. Both are NotFound when it is not
	// there.
	UpdateCall(ctx context.Context, c Call) error
	DeleteCall(ctx context.Context, tenant identity.TenantID, id identity.BotToolCallID) error
}
