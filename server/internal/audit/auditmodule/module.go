// Package auditmodule assembles the audit domain.
package auditmodule

import (
	"github.com/ahoy-network/ahoy/server/internal/audit"
	"github.com/ahoy-network/ahoy/server/internal/audit/adapters/auditpg"
	"github.com/ahoy-network/ahoy/server/internal/audit/auditsvc"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Deps are the module's dependencies.
type Deps struct{ Pool *pgxpool.Pool }

// Module is the assembled domain.
type Module struct {
	Commands audit.Commands
	Queries  audit.Queries
}

// New wires the module.
func New(d Deps) Module {
	svc := auditsvc.New(auditpg.New(d.Pool))
	return Module{Commands: svc, Queries: svc}
}
