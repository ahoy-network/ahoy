// Package teammodule assembles the team domain.
package teammodule

import (
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/platform"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/team/teamsvc"
	"github.com/ahoy-network/ahoy/server/internal/txn"
)

// Deps are the module's dependencies.
type Deps struct {
	Store     team.Store
	Directory team.Queries // the identity provider
	Tx        txn.Runner
	Events    event.Publisher
}

// Module is the assembled domain.
type Module struct {
	Commands team.Commands
	Queries  team.Queries
	Places   team.Places
	Tenants  platform.TenantResolver
}

// New wires the module.
func New(d Deps) Module {
	svc := teamsvc.New(d.Store, d.Directory, d.Tx, d.Events)
	return Module{Commands: svc, Queries: svc, Places: svc, Tenants: svc}
}
