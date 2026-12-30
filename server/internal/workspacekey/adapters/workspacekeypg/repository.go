// Package workspacekeypg is the Postgres adapter of workspacekey.Repository.
package workspacekeypg

import (
	"context"
	"errors"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository stores keys in the workspace_keys table.
type Repository struct{ pool *pgxpool.Pool }

var _ workspacekey.Repository = (*Repository)(nil)

// New returns a Repository over pool.
func New(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

const columns = `id, tenant_id, workspace_id, owner_id, name, hint, secret_hash, created_at, last_used_at, revoked_at, place, places, at_once`

func scan(row pgx.Row) (workspacekey.Key, error) {
	var k workspacekey.Key
	err := row.Scan(&k.ID, &k.Tenant, &k.Workspace, &k.Owner, &k.Name, &k.Hint, &k.Hash, &k.CreatedAt, &k.LastUsedAt, &k.RevokedAt,
		&k.Share.Place, &k.Share.Places, &k.Share.AtOnce)
	return k, err
}

func notFound() error { return errx.NotFound("workspace key not found") }

// Create implements workspacekey.Repository.
func (r *Repository) Create(ctx context.Context, k workspacekey.Key) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO workspace_keys (`+columns+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		k.ID, k.Tenant, k.Workspace, k.Owner, k.Name, k.Hint, k.Hash, k.CreatedAt, k.LastUsedAt, k.RevokedAt,
		k.Share.Place, k.Share.Places, k.Share.AtOnce)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return errx.Conflict("this secret already exists")
	}
	return errx.Wrap(err, "insert workspace key", errx.TypeInternal)
}

// Lock implements workspacekey.Repository.
func (r *Repository) Lock(ctx context.Context, tenant identity.TenantID, workspace identity.WorkspaceID, id identity.WorkspaceKeyID) (workspacekey.Key, error) {
	k, err := scan(database.Q(ctx, r.pool).QueryRow(ctx,
		`SELECT `+columns+` FROM workspace_keys WHERE tenant_id = $1 AND workspace_id = $2 AND id = $3 FOR UPDATE`, tenant, workspace, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return workspacekey.Key{}, notFound()
	}
	return k, errx.Wrap(err, "lock workspace key", errx.TypeInternal)
}

// Update implements workspacekey.Repository.
func (r *Repository) Update(ctx context.Context, k workspacekey.Key) error {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE workspace_keys SET revoked_at = $4 WHERE tenant_id = $1 AND workspace_id = $2 AND id = $3`,
		k.Tenant, k.Workspace, k.ID, k.RevokedAt)
	if err != nil {
		return errx.Wrap(err, "update workspace key", errx.TypeInternal)
	}
	if tag.RowsAffected() == 0 {
		return notFound()
	}
	return nil
}

// FindByHash implements workspacekey.Repository.
func (r *Repository) FindByHash(ctx context.Context, tenant identity.TenantID, hash []byte) (workspacekey.Key, error) {
	k, err := scan(database.Q(ctx, r.pool).QueryRow(ctx, `SELECT `+columns+` FROM workspace_keys WHERE tenant_id = $1 AND secret_hash = $2`, tenant, hash))
	if errors.Is(err, pgx.ErrNoRows) {
		return workspacekey.Key{}, notFound()
	}
	return k, errx.Wrap(err, "find workspace key", errx.TypeInternal)
}

// MarkUsed implements workspacekey.Repository.
func (r *Repository) MarkUsed(ctx context.Context, tenant identity.TenantID, id identity.WorkspaceKeyID, at time.Time) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE workspace_keys SET last_used_at = $3
		WHERE tenant_id = $1 AND id = $2 AND (last_used_at IS NULL OR last_used_at < $3)`, tenant, id, at)
	return errx.Wrap(err, "mark workspace key used", errx.TypeInternal)
}

// List implements workspacekey.Repository.
func (r *Repository) List(ctx context.Context, tenant identity.TenantID, workspace identity.WorkspaceID, page query.Pagination) (query.Paginated[workspacekey.Key], error) {
	page = page.Normalize()
	out := query.Paginated[workspacekey.Key]{Items: []workspacekey.Key{}}
	if err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT count(*) FROM workspace_keys WHERE tenant_id = $1 AND workspace_id = $2 AND revoked_at IS NULL`,
		tenant, workspace).Scan(&out.Page.Total); err != nil {
		return out, errx.Wrap(err, "count workspace keys", errx.TypeInternal)
	}
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT `+columns+` FROM workspace_keys WHERE tenant_id = $1 AND workspace_id = $2 AND revoked_at IS NULL
		ORDER BY created_at DESC, id LIMIT $3 OFFSET $4`, tenant, workspace, page.Limit, page.Offset)
	if err != nil {
		return out, errx.Wrap(err, "list workspace keys", errx.TypeInternal)
	}
	defer rows.Close()
	for rows.Next() {
		k, err := scan(rows)
		if err != nil {
			return out, errx.Wrap(err, "scan workspace key", errx.TypeInternal)
		}
		out.Items = append(out.Items, k)
	}
	if err := rows.Err(); err != nil {
		return out, errx.Wrap(err, "list workspace keys", errx.TypeInternal)
	}
	out.Page.Limit, out.Page.Offset = page.Limit, page.Offset
	return out, nil
}
