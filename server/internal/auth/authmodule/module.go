// Package authmodule assembles the auth domain.
package authmodule

import (
	"log/slog"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/auth"
	"github.com/ahoy-network/ahoy/server/internal/auth/adapters/authhttp"
	"github.com/ahoy-network/ahoy/server/internal/auth/adapters/authpg"
	"github.com/ahoy-network/ahoy/server/internal/auth/authsvc"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/platform"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Deps are the module's dependencies. Repository overrides Postgres (tests).
type Deps struct {
	Pool       *pgxpool.Pool
	Tx         txn.Runner
	Events     event.Publisher
	Repository auth.Repository
	Provider   auth.Provider
	Verifier   auth.Verifier
	Authorizer auth.Authorizer
	Tenants    platform.TenantResolver
	Places     team.Places
	Teams      team.Commands
	Joining    team.Joining
	Box        *secretbox.Box
	Log        *slog.Logger

	SessionTTL    time.Duration
	PostLogoutURL string
	HTTP          authhttp.Options
}

// Module is the assembled domain.
type Module struct {
	Commands auth.Commands
	Queries  auth.Queries
	HTTP     *authhttp.Handler
}

// New wires the module.
func New(d Deps) Module {
	repo := d.Repository
	if repo == nil {
		repo = authpg.New(d.Pool, d.Box)
	}
	svc := authsvc.New(d.Provider, d.Verifier, repo, d.Tenants, d.Tx, d.Events,
		authsvc.Options{SessionTTL: d.SessionTTL, PostLogoutURL: d.PostLogoutURL}, d.Log)
	return Module{Commands: svc, Queries: svc, HTTP: authhttp.New(svc, svc, d.Authorizer, d.Places, d.Teams, d.Joining, d.Box, d.HTTP, d.Log)}
}
