// Package livemodule assembles the live domain.
package livemodule

import (
	"context"
	"log/slog"

	"github.com/ahoy-network/ahoy/server/internal/live"
	"github.com/ahoy-network/ahoy/server/internal/live/adapters/livehttp"
	"github.com/ahoy-network/ahoy/server/internal/live/adapters/livepg"
	"github.com/ahoy-network/ahoy/server/internal/live/livesvc"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Deps are the module's dependencies.
type Deps struct {
	Pool   *pgxpool.Pool
	Rooms  room.Queries
	Guests team.Guests
	People person.Commands
	Log    *slog.Logger
	HTTP   livehttp.Options
}

// Module is the assembled domain.
type Module struct {
	Commands live.Commands
	Queries  live.Queries
	HTTP     *livehttp.Handler
	Listen   func(context.Context) // blocks, passing on what replicas announce
	Stop     func()                // ends every stream; an HTTP shutdown waits for them
}

// New wires the module.
func New(d Deps) Module {
	svc := livesvc.New(livepg.NewAnnouncer(d.Pool), d.Rooms, d.Guests, d.People, d.Log)
	return Module{
		Commands: svc, Queries: svc, HTTP: livehttp.New(svc, svc, d.Log, d.HTTP),
		Listen: func(ctx context.Context) { livepg.Listen(ctx, d.Pool, svc, d.Log) }, Stop: svc.Stop,
	}
}
