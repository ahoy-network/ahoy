// Package roommodule assembles the room domain.
package roommodule

import (
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/platform"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/room/adapters/roomhttp"
	"github.com/ahoy-network/ahoy/server/internal/room/adapters/roompg"
	"github.com/ahoy-network/ahoy/server/internal/room/roomsvc"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Deps are the module's dependencies.
type Deps struct {
	Pool        *pgxpool.Pool
	Tx          txn.Runner
	Events      event.Publisher
	Plans       platform.Plans
	People      person.Queries
	Workspaces  workspace.Queries
	Team        team.Queries
	Guests      team.Guests
	Invitations team.Invitations
}

// Module is the assembled domain.
type Module struct {
	Commands room.Commands
	Queries  room.Queries
	Agents   room.AgentCommands
	HTTP     *roomhttp.Handler
}

// New wires the module.
func New(d Deps) Module {
	svc := roomsvc.New(roomsvc.Deps{
		Repository: roompg.New(d.Pool), People: d.People, Workspaces: d.Workspaces, Team: d.Team, Guests: d.Guests, Invitations: d.Invitations,
		Plans: d.Plans, Tx: d.Tx, Events: d.Events,
	})
	return Module{Commands: svc, Queries: svc, Agents: svc, HTTP: roomhttp.New(svc, svc)}
}
