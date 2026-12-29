// Package machinemodule assembles the machine domain.
package machinemodule

import (
	"github.com/ahoy-network/ahoy/server/internal/auth"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/machine"
	"github.com/ahoy-network/ahoy/server/internal/machine/adapters/machinehttp"
	"github.com/ahoy-network/ahoy/server/internal/machine/adapters/machinepg"
	"github.com/ahoy-network/ahoy/server/internal/machine/machinesvc"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Deps are the module's dependencies.
type Deps struct {
	Pool    *pgxpool.Pool
	Tx      txn.Runner
	Events  event.Publisher
	SignIns auth.Commands
	People  person.Queries
	Places  team.Places
}

// Module is the assembled domain.
type Module struct {
	Commands machine.Commands
	Queries  machine.Queries
	HTTP     *machinehttp.Handler
}

// New wires the module.
func New(d Deps) Module {
	svc := machinesvc.New(machinesvc.Deps{Repository: machinepg.New(d.Pool), Tx: d.Tx, Events: d.Events})
	return Module{
		Commands: svc, Queries: svc,
		HTTP: machinehttp.New(machinehttp.Deps{Commands: svc, Queries: svc, SignIns: d.SignIns, People: d.People, Places: d.Places}),
	}
}
