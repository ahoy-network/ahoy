// Package teammodule assembles the team domain.
package teammodule

import (
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/platform"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teamhttp"
	"github.com/ahoy-network/ahoy/server/internal/team/teamsvc"
	"github.com/ahoy-network/ahoy/server/internal/txn"
)

// Deps are the module's dependencies.
type Deps struct {
	Store team.Store
	// Directory and Enrollment are the identity provider.
	Directory  team.Directory
	Enrollment team.Enrollment
	Founders   platform.Founders
	Tx         txn.Runner
	Events     event.Publisher
	First      identity.TenantID // the team of the installation itself
}

// Module is the assembled domain.
type Module struct {
	Commands team.Commands
	Queries  team.Queries
	Places   team.Places
	Tenants  platform.TenantResolver
	HTTP     *teamhttp.Handler
}

// New wires the module.
func New(d Deps) Module {
	svc := teamsvc.New(teamsvc.Deps(d))
	return Module{Commands: svc, Queries: svc, Places: svc, Tenants: svc, HTTP: teamhttp.New(svc, svc, svc)}
}
