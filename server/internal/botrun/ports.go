package botrun

import (
	"context"
	"io"
	"net"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Commands change how bots have to be, and who runs them.
type Commands interface {
	// Ask changes how a bot of owner has to be. To turn it on it needs a package
	// and every setting that the package requires.
	Ask(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID, input Ask) (Status, error)
	// TurnOff turns off a bot, whoever owns it. The caller has checked that by
	// administers the team.
	TurnOff(ctx context.Context, tenant identity.TenantID, by identity.UserID, workspace identity.WorkspaceID) error

	// AddRunner lets a runner in, in place of the one there was. It returns the
	// secret, which cannot be read again.
	AddRunner(ctx context.Context, tenant identity.TenantID, by identity.UserID, input Add) (Issued, error)
	// RemoveRunner takes the runner out. Without one it changes nothing.
	RemoveRunner(ctx context.Context, tenant identity.TenantID, by identity.UserID) error

	// Renew leaves nothing of the former owner in a bot that was handed over
	// then: its files go and, if it is on, it starts again with another key. It
	// does so once for each time.
	Renew(ctx context.Context, tenant identity.TenantID, workspace identity.WorkspaceID, handedOver time.Time) error
}

// Queries read how bots are.
type Queries interface {
	// Get is NotFound to anyone but the owner of the bot.
	Get(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID) (Status, error)
	// All returns every bot that was ever turned on and still exists, for
	// whoever administers the team.
	All(ctx context.Context, tenant identity.TenantID) ([]Listed, error)
	// Log asks the runner for the end of the log of a bot of owner, and waits
	// for it. It passes through memory and is not kept.
	Log(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID) (string, error)
	// Runner is a zero one when the team has none.
	Runner(ctx context.Context, tenant identity.TenantID) (Runner, error)
}

// Service is what a runner uses.
type Service interface {
	// Authenticate returns whose secret it is. Unauthorized for one that is
	// malformed, unknown or replaced, whichever it is.
	Authenticate(ctx context.Context, secret string) (Runner, error)
	// Work returns what has to be true as soon as it is not what mark names, or
	// the same once the time is up.
	Work(ctx context.Context, runner Runner, machine Machine, mark string, upTo time.Duration) (Work, error)
	// Report takes how a bot is. One that is not in the work changes nothing.
	Report(ctx context.Context, runner Runner, workspace identity.WorkspaceID, input Report) error
	// Key makes the key of an environment that is about to start, by its number
	// from 1, and revokes the one it had and those of the ones there are no
	// longer. It is Conflict when it has to be off.
	Key(ctx context.Context, runner Runner, workspace identity.WorkspaceID, place int) (string, error)
	// Package returns what a bot is built from, as a tar. It is NotFound for one
	// that is no longer the package of the bot.
	Package(ctx context.Context, runner Runner, workspace identity.WorkspaceID, id identity.BotPackageID) (io.ReadCloser, error)
	// PassLog gives a log to whoever is waiting for it.
	PassLog(ctx context.Context, runner Runner, workspace identity.WorkspaceID, input Log) error
}

// Line is how the server reaches what listens in an environment of a bot. It
// goes through the connection that the runner opened, because nobody calls the
// machine of the bots.
type Line interface {
	// Dial connects to a port of an environment. A bot that does not listen
	// there closes the connection.
	Dial(ctx context.Context, tenant identity.TenantID, workspace identity.WorkspaceID, place, port int) (net.Conn, error)
}

// Repository persists runs and runners. Another tenant's are not there.
type Repository interface {
	// Lock returns a run and holds it until the transaction ends. A bot that was
	// never turned on has one that is off.
	Lock(ctx context.Context, tenant identity.TenantID, workspace identity.WorkspaceID) (Run, error)
	// Find is Lock without holding it.
	Find(ctx context.Context, tenant identity.TenantID, workspace identity.WorkspaceID) (Run, error)
	Update(ctx context.Context, r Run) error
	Delete(ctx context.Context, tenant identity.TenantID, workspace identity.WorkspaceID) error
	// List returns every run, in the order of their workspaces.
	List(ctx context.Context, tenant identity.TenantID) ([]Run, error)

	// SetRunner replaces the runner of the tenant.
	SetRunner(ctx context.Context, r Runner) error
	// Runner is a zero one when there is none.
	Runner(ctx context.Context, tenant identity.TenantID) (Runner, error)
	DropRunner(ctx context.Context, tenant identity.TenantID) error
	// Seen notes that a runner is there, unless another took its place.
	Seen(ctx context.Context, tenant identity.TenantID, id identity.BotRunnerID, machine Machine, at time.Time) error
}
