// Package personmodule assembles the person domain.
package personmodule

import (
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/person/adapters/personhttp"
	"github.com/ahoy-network/ahoy/server/internal/person/adapters/personpg"
	"github.com/ahoy-network/ahoy/server/internal/person/personsvc"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Deps are the module's dependencies.
type Deps struct {
	Pool   *pgxpool.Pool
	Tx     txn.Runner
	Events event.Publisher
}

// Module is the assembled domain.
type Module struct {
	Commands person.Commands
	Queries  person.Queries
	HTTP     *personhttp.Handler
}

// New wires the module.
func New(d Deps) Module {
	svc := personsvc.New(personpg.New(d.Pool), d.Tx, d.Events)
	return Module{Commands: svc, Queries: svc, HTTP: personhttp.New(svc, svc)}
}
