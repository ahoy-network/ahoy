// Package contextdocmodule assembles the context domain.
package contextdocmodule

import (
	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/contextdoc/adapters/contextdochttp"
	"github.com/ahoy-network/ahoy/server/internal/contextdoc/adapters/contextdocpg"
	"github.com/ahoy-network/ahoy/server/internal/contextdoc/contextdocsvc"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Deps are the module's dependencies.
type Deps struct {
	Pool       *pgxpool.Pool
	Tx         txn.Runner
	Events     event.Publisher
	Rooms      room.Queries
	Workspaces workspace.Queries
}

// Module is the assembled domain.
type Module struct {
	Commands contextdoc.Commands
	Queries  contextdoc.Queries
	HTTP     *contextdochttp.Handler
}

// New wires the module.
func New(d Deps) Module {
	svc := contextdocsvc.New(contextdocsvc.Deps{
		Repository: contextdocpg.New(d.Pool), Rooms: d.Rooms, Workspaces: d.Workspaces, Tx: d.Tx, Events: d.Events,
	})
	return Module{Commands: svc, Queries: svc, HTTP: contextdochttp.New(svc, svc)}
}
