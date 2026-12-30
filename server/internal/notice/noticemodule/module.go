// Package noticemodule assembles the notice domain.
package noticemodule

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/notice/adapters/noticehttp"
	"github.com/ahoy-network/ahoy/server/internal/notice/adapters/noticepg"
	"github.com/ahoy-network/ahoy/server/internal/notice/noticesvc"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// waitFor is less than what the server and the proxies allow an answer to take.
const waitFor = 20 * time.Second

// Deps are the module's dependencies.
type Deps struct {
	Pool      *pgxpool.Pool
	Tx        txn.Runner
	Events    event.Publisher
	Rooms     room.Queries
	Messages  message.Commands
	Said      message.Queries
	Files     file.Commands
	Places    team.Places
	PublicURL string
	Box       *secretbox.Box // seals the keys with which services sign
}

// Module is the assembled domain.
type Module struct {
	Commands notice.Commands
	Queries  notice.Queries
	Agent    notice.AgentTools
	Programs notice.Programs
	HTTP     *noticehttp.Handler
}

// New wires the module.
func New(d Deps) Module {
	svc := noticesvc.New(noticesvc.Deps{
		Repository: noticepg.New(d.Pool, d.Box), Rooms: d.Rooms, Messages: d.Messages, Said: d.Said, Files: d.Files, Places: d.Places, Tx: d.Tx, Events: d.Events,
	})
	return Module{Commands: svc, Queries: svc, Agent: svc, Programs: svc, HTTP: noticehttp.New(svc, svc, svc, svc, d.PublicURL, waitFor)}
}
