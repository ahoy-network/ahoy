// Package appearancepg is the Postgres adapter of appearance.Repository and
// appearance.Finder.
package appearancepg

import (
	"context"
	"errors"

	"github.com/ahoy-network/ahoy/server/internal/appearance"
	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository stores one row per person.
type Repository struct {
	pool *pgxpool.Pool
}

var (
	_ appearance.Repository = (*Repository)(nil)
	_ appearance.Finder     = (*Repository)(nil)
)

// New returns a Repository over pool.
func New(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

// Save implements appearance.Repository.
func (r *Repository) Save(ctx context.Context, tenant identity.TenantID, user identity.UserID, a appearance.Appearance) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO appearances (user_id, tenant_id, theme) VALUES ($1, $2, $3)
		ON CONFLICT (user_id) DO UPDATE SET tenant_id = $2, theme = $3`, user, tenant, a.Theme)
	return errx.Wrap(err, "save an appearance", errx.TypeInternal)
}

// Find implements appearance.Finder.
func (r *Repository) Find(ctx context.Context, user identity.UserID) (appearance.Appearance, error) {
	var a appearance.Appearance
	err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT theme FROM appearances WHERE user_id = $1`, user).Scan(&a.Theme)
	if errors.Is(err, pgx.ErrNoRows) {
		return appearance.Appearance{}, nil
	}
	return a, errx.Wrap(err, "find an appearance", errx.TypeInternal)
}
