package botturn

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Commands change who has the turn.
type Commands interface {
	// Take asks for an environment of a bot. The person has it once the bot says
	// that it stopped.
	Take(ctx context.Context, tenant identity.TenantID, owner identity.UserID, bot identity.WorkspaceID, place int) (Turn, error)
	// Extend gives the person, from now, as long as a turn that begins.
	Extend(ctx context.Context, tenant identity.TenantID, owner identity.UserID, bot identity.WorkspaceID, place int) (Turn, error)
	// Give returns the turn to the bot, and answers what it had asked for there.
	Give(ctx context.Context, tenant identity.TenantID, owner identity.UserID, bot identity.WorkspaceID, place int, input Giving) (Turn, error)
	// Reply answers what a bot asked for.
	Reply(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.BotAskID, input Reply) error

	// Follow is how a process of a bot learns whose turn it is, and what the
	// person answered. Another process than the one that stopped ends the turn.
	Follow(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID, place int, run Run) (Standing, error)
	// Stopped says that the bot did, so the person has the turn.
	Stopped(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID, place int, run Run) error
	// Ask leaves something for the person to do. A conversation has one at a time:
	// another one takes its place.
	Ask(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID, place int, input NewAsk) error
	// Heard deletes an answer that the bot went on with.
	Heard(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID, id identity.BotAskID) error

	// End takes the turn from the person: the bot was turned off or started again.
	End(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID) error
	// ForgetBot deletes what there is of a bot.
	ForgetBot(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID) error
	// ForgetOwner deletes what there is of a bot for someone who no longer has it.
	ForgetOwner(ctx context.Context, tenant identity.TenantID, owner identity.UserID, bot identity.WorkspaceID) error
	// ForgetRoom deletes what a bot asked for in a room where it is not any more.
	ForgetRoom(ctx context.Context, tenant identity.TenantID, room identity.RoomID, bot identity.WorkspaceID) error
}

// Queries read the turns. A bot of someone else is NotFound.
type Queries interface {
	// Of returns every environment of a bot, in order.
	Of(ctx context.Context, tenant identity.TenantID, owner identity.UserID, bot identity.WorkspaceID) ([]Turn, error)
	// Asked returns what the bots of someone wait for them to do, from the oldest.
	Asked(ctx context.Context, tenant identity.TenantID, owner identity.UserID) ([]AskView, error)
}

// Repository stores them.
type Repository interface {
	// Lock makes the changes of the turns of a team go one by one, until the
	// transaction ends.
	Lock(ctx context.Context, tenant identity.TenantID) error
	// Turns returns the ones of a bot that were ever taken.
	Turns(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID) ([]Turn, error)
	SaveTurn(ctx context.Context, t Turn) error
	// AsksOf and AsksFor return requests from the oldest: of a bot, and for a person.
	AsksOf(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID) ([]Ask, error)
	AsksFor(ctx context.Context, tenant identity.TenantID, owner identity.UserID) ([]Ask, error)
	// SaveAsk adds a request, or changes its answer.
	SaveAsk(ctx context.Context, a Ask) error
	DeleteAsk(ctx context.Context, tenant identity.TenantID, id identity.BotAskID) error
	DeleteBot(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID) error
	DeleteOwner(ctx context.Context, tenant identity.TenantID, owner identity.UserID, bot identity.WorkspaceID) error
	DeleteRoom(ctx context.Context, tenant identity.TenantID, room identity.RoomID, bot identity.WorkspaceID) error
}
