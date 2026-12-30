package botrun

import (
	"context"
	"io"
	"net"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey"
)

// Commands change how bots have to be, and who runs them.
type Commands interface {
	// Ask changes how a bot of owner has to be. To turn it on it needs a package
	// and every setting that the package requires.
	Ask(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.ProgramID, input Ask) (Status, error)
	// TurnOff turns off a bot, whoever owns it. The caller has checked that by
	// administers the team.
	TurnOff(ctx context.Context, tenant identity.TenantID, by identity.UserID, workspace identity.ProgramID) error

	// Move has a bot run with another runner, where it starts without files. The
	// one it leaves deletes what it has of it as soon as it can.
	Move(ctx context.Context, tenant identity.TenantID, by identity.UserID, workspace identity.ProgramID, to identity.BotRunnerID) error

	// AddRunner lets another runner in. It returns the secret, which cannot be
	// read again. Two of a team have different names.
	AddRunner(ctx context.Context, tenant identity.TenantID, by identity.UserID, input Name) (Issued, error)
	RenameRunner(ctx context.Context, tenant identity.TenantID, by identity.UserID, id identity.BotRunnerID, input Name) (Runner, error)
	// ChangeRunnerKey gives a runner another secret. Its bots stay with it.
	ChangeRunnerKey(ctx context.Context, tenant identity.TenantID, by identity.UserID, id identity.BotRunnerID) (Issued, error)
	// RemoveRunner takes a runner out and turns off its bots, whose keys stop
	// working. One that is not there changes nothing.
	RemoveRunner(ctx context.Context, tenant identity.TenantID, by identity.UserID, id identity.BotRunnerID) error

	// Renew leaves nothing of the former owner in a bot that was handed over
	// then: its files go and, if it is on, it starts again with another key. It
	// does so once for each time.
	Renew(ctx context.Context, tenant identity.TenantID, workspace identity.ProgramID, handedOver time.Time) error
	// ForgetGone deletes the runs of programs that are not there any more and of
	// which no runner has anything. The others go when their runner says so.
	ForgetGone(ctx context.Context, tenant identity.TenantID) error
}

// Keys makes what a program shows to Ahoy. Each kind has its own.
type Keys interface {
	// Issue makes a key. A program that only has one at a time loses the one
	// before.
	Issue(ctx context.Context, p botpack.Program, share workspacekey.Share) (identity.WorkspaceKeyID, string, error)
	// Revoke stops a key. Another one that the program has goes on working, and
	// doing it again changes nothing.
	Revoke(ctx context.Context, p botpack.Program, id identity.WorkspaceKeyID) error
}

// Queries read how bots are.
type Queries interface {
	// Get is NotFound to anyone but the owner of the bot.
	Get(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.ProgramID) (Status, error)
	// All returns every bot with a package, for whoever administers the team.
	All(ctx context.Context, tenant identity.TenantID) ([]Listed, error)
	// Log asks the runner for the end of the log of a bot of owner, and waits
	// for it. It passes through memory and is not kept.
	Log(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.ProgramID) (string, error)
	// Runners returns those of the team, the first one that came first.
	Runners(ctx context.Context, tenant identity.TenantID) ([]Runner, error)
}

// Places says where each bot is.
type Places interface {
	// PlaceOf returns the runner of a bot, zero for one that has none.
	PlaceOf(ctx context.Context, tenant identity.TenantID, workspace identity.ProgramID) (identity.BotRunnerID, error)
}

// Service is what a runner uses. It gets nothing of the bots of another one.
type Service interface {
	// Authenticate returns whose secret it is. Unauthorized for one that is
	// malformed, unknown or replaced, whichever it is.
	Authenticate(ctx context.Context, secret string) (Runner, error)
	// Work returns what has to be true as soon as it is not what mark names, or
	// the same once the time is up.
	Work(ctx context.Context, runner Runner, machine Machine, mark string, upTo time.Duration) (Work, error)
	// Report takes how a bot is. One that is not in the work changes nothing.
	Report(ctx context.Context, runner Runner, workspace identity.ProgramID, input Report) error
	// Key makes the key of an environment that is about to start, by its number
	// from 1, and revokes the one it had and those of the ones there are no
	// longer. It is Conflict when it has to be off, or with another runner.
	Key(ctx context.Context, runner Runner, workspace identity.ProgramID, place int) (string, error)
	// Package returns what a bot is built from, as a tar. It is NotFound for one
	// that is no longer the package of the bot.
	Package(ctx context.Context, runner Runner, workspace identity.ProgramID, id identity.BotPackageID) (io.ReadCloser, error)
	// PassLog gives a log to whoever is waiting for it.
	PassLog(ctx context.Context, runner Runner, workspace identity.ProgramID, input Log) error
}

// Line is how the server reaches what listens in an environment of a bot. It
// goes through the connection that its runner opened, because nobody calls the
// machines of the bots.
type Line interface {
	// Dial connects to a port of an environment. A bot that does not listen
	// there closes the connection.
	Dial(ctx context.Context, tenant identity.TenantID, workspace identity.ProgramID, place, port int) (net.Conn, error)
}

// Repository persists runs and runners. Another tenant's are not there.
type Repository interface {
	// Lock returns a run and holds it until the transaction ends. A bot that was
	// never turned on has one that is off.
	Lock(ctx context.Context, tenant identity.TenantID, workspace identity.ProgramID) (Run, error)
	// Find is Lock without holding it.
	Find(ctx context.Context, tenant identity.TenantID, workspace identity.ProgramID) (Run, error)
	Update(ctx context.Context, r Run) error
	Delete(ctx context.Context, tenant identity.TenantID, workspace identity.ProgramID) error
	// List returns every run, in the order of their workspaces.
	List(ctx context.Context, tenant identity.TenantID) ([]Run, error)

	// Runners returns those of the tenant, the first one that came first.
	Runners(ctx context.Context, tenant identity.TenantID) ([]Runner, error)
	// LockRunners is Runners, and holds which there are until the transaction
	// ends. Who takes a run too takes it after this.
	LockRunners(ctx context.Context, tenant identity.TenantID) ([]Runner, error)
	// SetRunner adds a runner, or changes the one with its id.
	SetRunner(ctx context.Context, r Runner) error
	DropRunner(ctx context.Context, tenant identity.TenantID, id identity.BotRunnerID) error
	// Seen notes that a runner is there.
	Seen(ctx context.Context, tenant identity.TenantID, id identity.BotRunnerID, machine Machine, at time.Time) error
}
