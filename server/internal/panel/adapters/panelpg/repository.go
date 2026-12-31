// Package panelpg is the Postgres adapter of panel.Repository.
package panelpg

import (
	"context"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/panel"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository stores panels in the panels table.
type Repository struct{ pool *pgxpool.Pool }

var _ panel.Repository = (*Repository)(nil)

// New returns a Repository over pool.
func New(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

// Save implements panel.Repository.
func (r *Repository) Save(ctx context.Context, p panel.Panel) (bool, error) {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO panels AS p (tenant_id, source_id, page, room_id, shown, guests, updated_by, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (source_id, page) DO UPDATE SET room_id = $4, shown = $5, guests = $6, updated_by = $7, updated_at = $8
		WHERE p.tenant_id = $1 AND (p.room_id, p.shown, p.guests) IS DISTINCT FROM ($4, $5, $6)`,
		p.Tenant, p.Source, p.Page, p.Room, p.Shown, p.Guests, p.UpdatedBy, p.UpdatedAt)
	return tag.RowsAffected() > 0, errx.Wrap(err, "save panel", errx.TypeInternal)
}

// Forget implements panel.Repository.
func (r *Repository) Forget(ctx context.Context, tenant identity.TenantID, source identity.NoticeSourceID, before time.Time) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `DELETE FROM panels WHERE tenant_id = $1 AND source_id = $2 AND updated_at < $3`, tenant, source, before)
	return errx.Wrap(err, "forget panels", errx.TypeInternal)
}

// List implements panel.Repository.
func (r *Repository) List(ctx context.Context, tenant identity.TenantID, in identity.RoomID) ([]panel.Panel, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT tenant_id, source_id, page, room_id, shown, guests, updated_by, updated_at
		FROM panels WHERE tenant_id = $1 AND room_id = $2 ORDER BY source_id, page`, tenant, in)
	if err != nil {
		return nil, errx.Wrap(err, "list panels", errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (panel.Panel, error) {
		var p panel.Panel
		err := row.Scan(&p.Tenant, &p.Source, &p.Page, &p.Room, &p.Shown, &p.Guests, &p.UpdatedBy, &p.UpdatedAt)
		p.UpdatedAt = p.UpdatedAt.UTC()
		return p, err
	})
	return out, errx.Wrap(err, "list panels", errx.TypeInternal)
}
