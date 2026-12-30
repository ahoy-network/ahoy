// Package botrunmodule wires the running of bots.
package botrunmodule

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/botrun"
	"github.com/ahoy-network/ahoy/server/internal/botrun/adapters/botrunhttp"
	"github.com/ahoy-network/ahoy/server/internal/botrun/adapters/botrunline"
	"github.com/ahoy-network/ahoy/server/internal/botrun/adapters/botrunpg"
	"github.com/ahoy-network/ahoy/server/internal/botrun/botrunsvc"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/live"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey"
	"github.com/jackc/pgx/v5/pgxpool"
)

// waitFor is less than what the server and the proxies allow an answer to take.
const waitFor = 20 * time.Second

// Deps are the module's dependencies.
type Deps struct {
	Pool       *pgxpool.Pool
	Tx         txn.Runner
	Events     event.Publisher
	Workspaces workspace.Queries
	Packages   botpack.Queries
	Site       botpack.Site
	Keys       workspacekey.Commands
	Notices    live.Commands
}

// Module is the assembled domain.
type Module struct {
	Commands botrun.Commands
	Queries  botrun.Queries
	HTTP     *botrunhttp.Handler
	Line     *botrunline.Lines
}

// New wires the module.
func New(d Deps) Module {
	svc := botrunsvc.New(botrunsvc.Deps{Repository: botrunpg.New(d.Pool), Workspaces: d.Workspaces, Packages: d.Packages, Site: d.Site, Keys: d.Keys,
		Notices: d.Notices, Tx: d.Tx, Events: d.Events})
	lines := botrunline.New(svc)
	return Module{Commands: svc, Queries: svc, HTTP: botrunhttp.New(svc, svc, svc, lines, waitFor), Line: lines}
}
