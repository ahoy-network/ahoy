// Package appearancemodule assembles the appearance domain.
package appearancemodule

import (
	"github.com/ahoy-network/ahoy/server/internal/appearance/adapters/appearancehttp"
	"github.com/ahoy-network/ahoy/server/internal/appearance/adapters/appearancepg"
	"github.com/ahoy-network/ahoy/server/internal/appearance/appearancesvc"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Module is the assembled domain.
type Module struct {
	HTTP *appearancehttp.Handler
}

// New wires the module.
func New(pool *pgxpool.Pool) Module {
	repo := appearancepg.New(pool)
	svc := appearancesvc.New(repo, repo)
	return Module{HTTP: appearancehttp.New(svc, svc)}
}
