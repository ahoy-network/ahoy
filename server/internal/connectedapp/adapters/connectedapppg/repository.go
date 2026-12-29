// Package connectedapppg is the Postgres adapter of connectedapp.Repository.
package connectedapppg

import (
	"context"
	"errors"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/connectedapp"
	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository stores apps in the connected_apps table.
type Repository struct{ pool *pgxpool.Pool }

var _ connectedapp.Repository = (*Repository)(nil)

// New returns a Repository over pool.
func New(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

const columns = `id, tenant_id, user_id, client, name, connected_at, last_used_at, disconnected_at, sign_in_after`

func scan(row pgx.CollectableRow) (connectedapp.App, error) {
	var a connectedapp.App
	err := row.Scan(&a.ID, &a.Tenant, &a.User, &a.Client, &a.Name, &a.ConnectedAt, &a.LastUsedAt, &a.DisconnectedAt, &a.SignInAfter)
	return a, err
}

func notFound() error { return errx.NotFound("connected app not found") }

func (r *Repository) one(ctx context.Context, what, where string, args ...any) (connectedapp.App, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT `+columns+` FROM connected_apps WHERE `+where, args...)
	if err != nil {
		return connectedapp.App{}, errx.Wrap(err, what, errx.TypeInternal)
	}
	a, err := pgx.CollectExactlyOneRow(rows, scan)
	if errors.Is(err, pgx.ErrNoRows) {
		return connectedapp.App{}, notFound()
	}
	return a, errx.Wrap(err, what, errx.TypeInternal)
}

// Create implements connectedapp.Repository.
func (r *Repository) Create(ctx context.Context, a connectedapp.App) (bool, error) {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO connected_apps (`+columns+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (tenant_id, user_id, client) DO NOTHING`,
		a.ID, a.Tenant, a.User, a.Client, a.Name, a.ConnectedAt, a.LastUsedAt, a.DisconnectedAt, a.SignInAfter)
	return tag.RowsAffected() == 1, errx.Wrap(err, "insert connected app", errx.TypeInternal)
}

// Lock implements connectedapp.Repository.
func (r *Repository) Lock(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.ConnectedAppID) (connectedapp.App, error) {
	return r.one(ctx, "lock connected app", `tenant_id = $1 AND user_id = $2 AND id = $3 FOR UPDATE`, tenant, user, id)
}

// Find implements connectedapp.Repository.
func (r *Repository) Find(ctx context.Context, tenant identity.TenantID, user identity.UserID, client string) (connectedapp.App, error) {
	return r.one(ctx, "find connected app", `tenant_id = $1 AND user_id = $2 AND client = $3`, tenant, user, client)
}

// Update implements connectedapp.Repository.
func (r *Repository) Update(ctx context.Context, a connectedapp.App) error {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE connected_apps SET connected_at = $4, last_used_at = $5, disconnected_at = $6, sign_in_after = $7
		WHERE tenant_id = $1 AND user_id = $2 AND id = $3`, a.Tenant, a.User, a.ID, a.ConnectedAt, a.LastUsedAt, a.DisconnectedAt, a.SignInAfter)
	if err != nil {
		return errx.Wrap(err, "update connected app", errx.TypeInternal)
	}
	if tag.RowsAffected() == 0 {
		return notFound()
	}
	return nil
}

// MarkUsed implements connectedapp.Repository.
func (r *Repository) MarkUsed(ctx context.Context, tenant identity.TenantID, id identity.ConnectedAppID, at time.Time) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx,
		`UPDATE connected_apps SET last_used_at = $3 WHERE tenant_id = $1 AND id = $2 AND last_used_at < $3`, tenant, id, at)
	return errx.Wrap(err, "mark connected app used", errx.TypeInternal)
}

// List implements connectedapp.Repository.
func (r *Repository) List(ctx context.Context, tenant identity.TenantID, user identity.UserID) ([]connectedapp.App, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT `+columns+` FROM connected_apps
		WHERE tenant_id = $1 AND user_id = $2 AND disconnected_at IS NULL ORDER BY connected_at DESC, id`, tenant, user)
	if err != nil {
		return nil, errx.Wrap(err, "list connected apps", errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, scan)
	return out, errx.Wrap(err, "list connected apps", errx.TypeInternal)
}
