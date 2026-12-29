// Package schedulemodule assembles the schedule domain.
package schedulemodule

import (
	"context"
	"log/slog"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/schedule"
	"github.com/ahoy-network/ahoy/server/internal/schedule/adapters/schedulehttp"
	"github.com/ahoy-network/ahoy/server/internal/schedule/adapters/schedulepg"
	"github.com/ahoy-network/ahoy/server/internal/schedule/schedulesvc"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// lookEvery is how late a message may be sent.
const lookEvery = 5 * time.Second

// Deps are the module's dependencies.
type Deps struct {
	Pool     *pgxpool.Pool
	Tx       txn.Runner
	Events   event.Publisher
	Rooms    room.Queries
	Messages message.Commands
	Places   team.Places
	Log      *slog.Logger
}

// Module is the assembled domain.
type Module struct {
	Commands schedule.Commands
	Queries  schedule.Queries
	HTTP     *schedulehttp.Handler
	log      *slog.Logger
}

// New wires the module.
func New(d Deps) Module {
	repo := schedulepg.New(d.Pool)
	svc := schedulesvc.New(schedulesvc.Deps{
		Repository: repo, Finder: repo, Rooms: d.Rooms, Messages: d.Messages, Places: d.Places, Tx: d.Tx, Events: d.Events,
	})
	return Module{Commands: svc, Queries: svc, HTTP: schedulehttp.New(svc, svc), log: d.Log}
}

// Run sends what reaches its time until ctx is done.
func (m Module) Run(ctx context.Context) {
	tick := time.NewTicker(lookEvery)
	defer tick.Stop()
	for {
		if _, err := m.Commands.SendDue(ctx); err != nil && ctx.Err() == nil {
			m.log.Error("a scheduled message was not sent; it will be tried again", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
