// Package noticepg is the Postgres adapter of notice.Repository.
package noticepg

import (
	"context"
	"errors"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository stores sources in the notice_sources table.
type Repository struct{ pool *pgxpool.Pool }

var _ notice.Repository = (*Repository)(nil)

// New returns a Repository over pool.
func New(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

const selectSource = `SELECT id, tenant_id, room_id, name, hint, secret_hash, created_by, created_at, last_used_at FROM notice_sources WHERE tenant_id = $1`

func scan(row pgx.CollectableRow) (notice.Source, error) {
	var s notice.Source
	err := row.Scan(&s.ID, &s.Tenant, &s.Room, &s.Name, &s.Hint, &s.Hash, &s.CreatedBy, &s.CreatedAt, &s.LastUsedAt)
	return s, err
}

func notFound() error { return errx.NotFound("notices not found") }

func (r *Repository) one(ctx context.Context, sql string, args ...any) (notice.Source, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, sql, args...)
	if err != nil {
		return notice.Source{}, errx.Wrap(err, "find notice source", errx.TypeInternal)
	}
	s, err := pgx.CollectExactlyOneRow(rows, scan)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, notFound()
	}
	return s, errx.Wrap(err, "find notice source", errx.TypeInternal)
}

// Create implements notice.Repository.
func (r *Repository) Create(ctx context.Context, s notice.Source) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO notice_sources
		(id, tenant_id, room_id, name, hint, secret_hash, created_by, created_at, last_used_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		s.ID, s.Tenant, s.Room, s.Name, s.Hint, s.Hash, s.CreatedBy, s.CreatedAt, s.LastUsedAt)
	return errx.Wrap(err, "insert notice source", errx.TypeInternal)
}

// Lock implements notice.Repository.
func (r *Repository) Lock(ctx context.Context, tenant identity.TenantID, in identity.RoomID, id identity.NoticeSourceID) (notice.Source, error) {
	return r.one(ctx, selectSource+` AND room_id = $2 AND id = $3 FOR UPDATE`, tenant, in, id)
}

// Delete implements notice.Repository.
func (r *Repository) Delete(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `DELETE FROM notice_sources WHERE tenant_id = $1 AND id = $2`, tenant, id)
	return errx.Wrap(err, "delete notice source", errx.TypeInternal)
}

// FindByHash implements notice.Repository.
func (r *Repository) FindByHash(ctx context.Context, tenant identity.TenantID, hash []byte) (notice.Source, error) {
	return r.one(ctx, selectSource+` AND secret_hash = $2`, tenant, hash)
}

// Use implements notice.Repository.
func (r *Repository) Use(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID, at time.Time) (int, error) {
	var used int
	err := database.Q(ctx, r.pool).QueryRow(ctx, `UPDATE notice_sources SET last_used_at = $3,
		used = CASE WHEN date_trunc('minute', last_used_at) = date_trunc('minute', $3::timestamptz) THEN used + 1 ELSE 1 END
		WHERE tenant_id = $1 AND id = $2 RETURNING used`, tenant, id, at).Scan(&used)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, notFound()
	}
	return used, errx.Wrap(err, "use notice source", errx.TypeInternal)
}

// List implements notice.Repository.
func (r *Repository) List(ctx context.Context, tenant identity.TenantID, in identity.RoomID, page query.Pagination) (query.Paginated[notice.Source], error) {
	page = page.Normalize()
	out := query.Paginated[notice.Source]{Items: []notice.Source{}}
	out.Page.Limit, out.Page.Offset = page.Limit, page.Offset
	if err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT count(*) FROM notice_sources WHERE tenant_id = $1 AND room_id = $2`, tenant, in).Scan(&out.Page.Total); err != nil {
		return out, errx.Wrap(err, "count notice sources", errx.TypeInternal)
	}
	rows, err := database.Q(ctx, r.pool).Query(ctx, selectSource+` AND room_id = $2 ORDER BY created_at DESC, id LIMIT $3 OFFSET $4`, tenant, in, page.Limit, page.Offset)
	if err != nil {
		return out, errx.Wrap(err, "list notice sources", errx.TypeInternal)
	}
	out.Items, err = pgx.CollectRows(rows, scan)
	return out, errx.Wrap(err, "list notice sources", errx.TypeInternal)
}
