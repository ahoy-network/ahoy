// Package inboxmodule assembles the inbox domain.
package inboxmodule

import (
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/inbox"
	"github.com/ahoy-network/ahoy/server/internal/inbox/adapters/inboxhttp"
	"github.com/ahoy-network/ahoy/server/internal/inbox/adapters/inboxpg"
	"github.com/ahoy-network/ahoy/server/internal/inbox/inboxsvc"
	"github.com/ahoy-network/ahoy/server/internal/message"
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
	Messages   message.Queries
	Rooms      room.Queries
	Workspaces workspace.Queries
}

// Module is the assembled domain.
type Module struct {
	Commands inbox.Commands
	Queries  inbox.Queries
	HTTP     *inboxhttp.Handler
}

// New wires the module.
func New(d Deps) Module {
	svc := inboxsvc.New(inboxsvc.Deps{
		Repository: inboxpg.New(d.Pool), Messages: d.Messages, Rooms: d.Rooms, Workspaces: d.Workspaces, Tx: d.Tx, Events: d.Events,
	})
	return Module{Commands: svc, Queries: svc, HTTP: inboxhttp.New(svc, svc)}
}
