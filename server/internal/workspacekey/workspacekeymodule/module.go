// Package workspacekeymodule assembles the workspacekey domain.
package workspacekeymodule

import (
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey/adapters/workspacekeyhttp"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey/adapters/workspacekeypg"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey/workspacekeysvc"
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
	Commands workspacekey.Commands
	Queries  workspacekey.Queries
	HTTP     *workspacekeyhttp.Handler
}

// New wires the module.
func New(d Deps) Module {
	svc := workspacekeysvc.New(workspacekeysvc.Deps{
		Repository: workspacekeypg.New(d.Pool), Workspaces: d.Workspaces, Tx: d.Tx, Events: d.Events,
	})
	return Module{Commands: svc, Queries: svc, HTTP: workspacekeyhttp.New(svc, svc)}
}
