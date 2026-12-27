// Package iammodule assembles the provisioning domain.
package iammodule

import (
	"log/slog"

	"github.com/ahoy-network/ahoy/server/internal/iam"
	"github.com/ahoy-network/ahoy/server/internal/iam/adapters/iampg"
	"github.com/ahoy-network/ahoy/server/internal/iam/iamsvc"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Deps are the module's dependencies. Repository overrides Postgres (tests).
type Deps struct {
	Pool        *pgxpool.Pool
	Box         *secretbox.Box // seals the service account's secret
	Provisioner iam.Provisioner
	Repository  iam.Repository
	Log         *slog.Logger
}

// Module is the assembled domain.
type Module struct {
	Commands iam.Commands
	Queries  iam.Queries
}

// New wires the module.
func New(d Deps) Module {
	repo := d.Repository
	if repo == nil {
		repo = iampg.New(d.Pool, d.Box)
	}
	svc := iamsvc.New(d.Provisioner, repo, d.Log)
	return Module{Commands: svc, Queries: svc}
}
