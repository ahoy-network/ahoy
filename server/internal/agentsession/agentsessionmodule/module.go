// Package agentsessionmodule assembles the agentsession domain.
package agentsessionmodule

import (
	"github.com/ahoy-network/ahoy/server/internal/agentsession"
	"github.com/ahoy-network/ahoy/server/internal/agentsession/adapters/agentsessionhttp"
	"github.com/ahoy-network/ahoy/server/internal/agentsession/adapters/agentsessionpg"
	"github.com/ahoy-network/ahoy/server/internal/agentsession/agentsessionsvc"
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
	Workspaces workspace.Queries
}

// Module is the assembled domain.
type Module struct {
	Commands agentsession.Commands
	Queries  agentsession.Queries
	HTTP     *agentsessionhttp.Handler
}

// New wires the module.
func New(d Deps) Module {
	svc := agentsessionsvc.New(agentsessionsvc.Deps{
		Repository: agentsessionpg.New(d.Pool), Workspaces: d.Workspaces, Tx: d.Tx, Events: d.Events,
	})
	return Module{Commands: svc, Queries: svc, HTTP: agentsessionhttp.New(svc)}
}
