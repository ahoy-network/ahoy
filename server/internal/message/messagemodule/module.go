// Package messagemodule assembles the message domain.
package messagemodule

import (
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/message/adapters/messagehttp"
	"github.com/ahoy-network/ahoy/server/internal/message/adapters/messagepg"
	"github.com/ahoy-network/ahoy/server/internal/message/messagesvc"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Deps are the module's dependencies.
type Deps struct {
	Pool    *pgxpool.Pool
	Tx      txn.Runner
	Events  event.Publisher
	Rooms   room.Queries
	Files   file.Queries
	Sending file.Commands
}

// Module is the assembled domain.
type Module struct {
	Commands message.Commands
	Queries  message.Queries
	HTTP     *messagehttp.Handler
}

// New wires the module.
func New(d Deps) Module {
	svc := messagesvc.New(messagesvc.Deps{Repository: messagepg.New(d.Pool), Rooms: d.Rooms, Files: d.Files, Sending: d.Sending, Tx: d.Tx, Events: d.Events})
	return Module{Commands: svc, Queries: svc, HTTP: messagehttp.New(svc, svc)}
}
