// Package botturnmodule assembles the botturn domain.
package botturnmodule

import (
	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/botturn"
	"github.com/ahoy-network/ahoy/server/internal/botturn/adapters/botturnhttp"
	"github.com/ahoy-network/ahoy/server/internal/botturn/adapters/botturnpg"
	"github.com/ahoy-network/ahoy/server/internal/botturn/botturnsvc"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Deps are the module's dependencies.
type Deps struct {
	Pool       *pgxpool.Pool
	Tx         txn.Runner
	Events     event.Publisher
	Packages   botpack.Queries
	Workspaces workspace.Queries
}

// Module is the assembled domain.
type Module struct {
	Commands botturn.Commands
	Queries  botturn.Queries
	HTTP     *botturnhttp.Handler
}

// New wires the module.
func New(d Deps) Module {
	svc := botturnsvc.New(botturnsvc.Deps{Repository: botturnpg.New(d.Pool), Packages: d.Packages, Workspaces: d.Workspaces, Tx: d.Tx, Events: d.Events})
	return Module{Commands: svc, Queries: svc, HTTP: botturnhttp.New(svc, svc)}
}
