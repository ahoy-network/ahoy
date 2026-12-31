// Package panelmodule assembles the panel domain.
package panelmodule

import (
	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/panel"
	"github.com/ahoy-network/ahoy/server/internal/panel/adapters/panelhttp"
	"github.com/ahoy-network/ahoy/server/internal/panel/adapters/panelpg"
	"github.com/ahoy-network/ahoy/server/internal/panel/panelsvc"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Deps are the module's dependencies.
type Deps struct {
	Pool       *pgxpool.Pool
	Tx         txn.Runner
	Events     event.Publisher
	Rooms      room.Queries
	Guests     team.Guests
	Places     team.Places
	Connectors notice.Programs
	Packages   botpack.Queries
	Site       botpack.Site
}

// Module is the assembled domain.
type Module struct {
	Commands panel.Commands
	Queries  panel.Queries
	HTTP     *panelhttp.Handler
}

// New wires the module.
func New(d Deps) Module {
	svc := panelsvc.New(panelsvc.Deps{
		Repository: panelpg.New(d.Pool), Rooms: d.Rooms, Guests: d.Guests, Places: d.Places, Connectors: d.Connectors, Packages: d.Packages, Site: d.Site, Tx: d.Tx, Events: d.Events,
	})
	return Module{Commands: svc, Queries: svc, HTTP: panelhttp.New(svc, svc)}
}
