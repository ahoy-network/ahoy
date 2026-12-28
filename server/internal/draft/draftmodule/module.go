// Package draftmodule assembles the draft domain.
package draftmodule

import (
	"github.com/ahoy-network/ahoy/server/internal/draft"
	"github.com/ahoy-network/ahoy/server/internal/draft/adapters/drafthttp"
	"github.com/ahoy-network/ahoy/server/internal/draft/adapters/draftpg"
	"github.com/ahoy-network/ahoy/server/internal/draft/draftsvc"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/file"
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
	Posting    message.Commands
	Rooms      room.Queries
	Workspaces workspace.Queries
	Files      file.Queries
	Sending    file.Commands
}

// Agent is what an agent does with drafts.
type Agent struct {
	Commands draft.AgentCommands
	Queries  draft.AgentQueries
}

// Module is the assembled domain.
type Module struct {
	Commands draft.Commands
	Queries  draft.Queries
	Agent    Agent
	HTTP     *drafthttp.Handler
}

// New wires the module.
func New(d Deps) Module {
	svc := draftsvc.New(draftsvc.Deps{
		Repository: draftpg.New(d.Pool), Messages: d.Messages, Posting: d.Posting, Rooms: d.Rooms, Workspaces: d.Workspaces, Files: d.Files, Sending: d.Sending, Tx: d.Tx, Events: d.Events,
	})
	return Module{Commands: svc, Queries: svc, Agent: Agent{Commands: svc, Queries: svc}, HTTP: drafthttp.New(svc, svc)}
}
