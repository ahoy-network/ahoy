// Package noticemodule assembles the notice domain.
package noticemodule

import (
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/notice/adapters/noticehttp"
	"github.com/ahoy-network/ahoy/server/internal/notice/adapters/noticepg"
	"github.com/ahoy-network/ahoy/server/internal/notice/noticesvc"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Deps are the module's dependencies.
type Deps struct {
	Pool      *pgxpool.Pool
	Tx        txn.Runner
	Events    event.Publisher
	Rooms     room.Queries
	Messages  message.Commands
	Places    team.Places
	PublicURL string
}

// Module is the assembled domain.
type Module struct {
	Commands notice.Commands
	Queries  notice.Queries
	HTTP     *noticehttp.Handler
}

// New wires the module.
func New(d Deps) Module {
	svc := noticesvc.New(noticesvc.Deps{
		Repository: noticepg.New(d.Pool), Rooms: d.Rooms, Messages: d.Messages, Places: d.Places, Tx: d.Tx, Events: d.Events,
	})
	return Module{Commands: svc, Queries: svc, HTTP: noticehttp.New(svc, svc, d.PublicURL)}
}
