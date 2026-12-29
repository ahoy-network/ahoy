// Package connectedappmodule assembles the connectedapp domain.
package connectedappmodule

import (
	"github.com/ahoy-network/ahoy/server/internal/connectedapp"
	"github.com/ahoy-network/ahoy/server/internal/connectedapp/adapters/connectedapphttp"
	"github.com/ahoy-network/ahoy/server/internal/connectedapp/adapters/connectedapppg"
	"github.com/ahoy-network/ahoy/server/internal/connectedapp/connectedappsvc"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/platform"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Deps are the module's dependencies.
type Deps struct {
	Pool       *pgxpool.Pool
	Tx         txn.Runner
	Events     event.Publisher
	Tenants    platform.TenantResolver
	Members    connectedapp.Members
	Enrollment connectedapp.Enrollment
	Verifier   connectedapp.Verifier // nil lets no app in
	Address    string                // what people give to the app; empty when there is no verifier
}

// Module is the assembled domain.
type Module struct {
	Commands connectedapp.Commands
	Queries  connectedapp.Queries
	HTTP     *connectedapphttp.Handler
}

// New wires the module.
func New(d Deps) Module {
	svc := connectedappsvc.New(connectedappsvc.Deps{
		Repository: connectedapppg.New(d.Pool), Verifier: d.Verifier, Tenants: d.Tenants, Members: d.Members, Enrollment: d.Enrollment, Tx: d.Tx, Events: d.Events,
	})
	return Module{Commands: svc, Queries: svc, HTTP: connectedapphttp.New(svc, svc, d.Address)}
}
