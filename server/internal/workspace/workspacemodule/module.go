// Package workspacemodule assembles the workspace domain: Postgres repository,
// service and HTTP handler. It is the only place those are wired together.
package workspacemodule

import (
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/platform"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacehttp"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacepg"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacesvc"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Deps are the module's dependencies. Repository overrides the Postgres
// adapter (tests).
type Deps struct {
	Pool       *pgxpool.Pool
	Tx         txn.Runner
	Events     event.Publisher
	Plans      platform.Plans
	Team       team.Queries
	Repository workspace.Repository
}

// Module is the assembled domain.
type Module struct {
	Commands workspace.Commands
	Queries  workspace.Queries
	HTTP     *workspacehttp.Handler
}

// New wires the module.
func New(deps Deps) Module {
	repo := deps.Repository
	if repo == nil {
		repo = workspacepg.New(deps.Pool)
	}
	svc := workspacesvc.New(repo, deps.Plans, deps.Tx, deps.Events).WithTeam(deps.Team)
	return Module{Commands: svc, Queries: svc, HTTP: workspacehttp.New(svc, svc)}
}
