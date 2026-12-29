// Package picturemodule assembles the picture domain.
package picturemodule

import (
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/picture"
	"github.com/ahoy-network/ahoy/server/internal/picture/adapters/picturehttp"
	"github.com/ahoy-network/ahoy/server/internal/picture/adapters/picturepg"
	"github.com/ahoy-network/ahoy/server/internal/picture/picturesvc"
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
	Workspaces workspace.Queries
	Rooms      room.Queries
}

// Module is the assembled domain.
type Module struct {
	Commands picture.Commands
	Queries  picture.Queries
	HTTP     *picturehttp.Handler
}

// New wires the module.
func New(d Deps) Module {
	svc := picturesvc.New(picturepg.New(d.Pool), d.Workspaces, d.Rooms, d.Tx, d.Events)
	return Module{Commands: svc, Queries: svc, HTTP: picturehttp.New(svc, svc)}
}
