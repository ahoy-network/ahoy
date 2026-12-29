// Package botpackmodule assembles the botpack domain.
package botpackmodule

import (
	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/botpack/adapters/botpackhttp"
	"github.com/ahoy-network/ahoy/server/internal/botpack/adapters/botpackpg"
	"github.com/ahoy-network/ahoy/server/internal/botpack/botpacksvc"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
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
	Site       botpack.Site
	Box        *secretbox.Box // seals what people write as secrets
}

// Module is the assembled domain.
type Module struct {
	Commands botpack.Commands
	Queries  botpack.Queries
	HTTP     *botpackhttp.Handler
}

// New wires the module.
func New(d Deps) Module {
	svc := botpacksvc.New(botpackpg.New(d.Pool, d.Box), d.Workspaces, d.Tx, d.Events)
	return Module{Commands: svc, Queries: svc, HTTP: botpackhttp.New(svc, svc, d.Site)}
}
