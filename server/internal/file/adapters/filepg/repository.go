// Package filepg is the Postgres adapter of file.Repository.
package filepg

import (
	"context"
	"errors"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository stores files in the files and file_policies tables.
type Repository struct{ pool *pgxpool.Pool }

var _ file.Repository = (*Repository)(nil)

// New returns a Repository over pool.
func New(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

func (r *Repository) exec(ctx context.Context, what, sql string, args ...any) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, sql, args...)
	return errx.Wrap(err, what, errx.TypeInternal)
}

// Policy implements file.Repository.
func (r *Repository) Policy(ctx context.Context, tenant identity.TenantID) (file.Policy, error) {
	var p file.Policy
	err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT people, agents, max_bytes, space_bytes FROM file_policies WHERE tenant_id = $1`, tenant).
		Scan(&p.People, &p.Agents, &p.MaxBytes, &p.SpaceBytes)
	if errors.Is(err, pgx.ErrNoRows) {
		return file.DefaultPolicy(), nil
	}
	return p, errx.Wrap(err, "find file policy", errx.TypeInternal)
}

// LockPolicy implements file.Repository. The lock belongs to no row, because a
// team that never changed its policy has none.
func (r *Repository) LockPolicy(ctx context.Context, tenant identity.TenantID) (file.Policy, error) {
	if err := r.exec(ctx, "lock files", `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "files:"+tenant.String()); err != nil {
		return file.Policy{}, err
	}
	return r.Policy(ctx, tenant)
}

// SavePolicy implements file.Repository.
func (r *Repository) SavePolicy(ctx context.Context, tenant identity.TenantID, p file.Policy, by identity.UserID, at time.Time) error {
	return r.exec(ctx, "save file policy", `INSERT INTO file_policies (tenant_id, people, agents, max_bytes, space_bytes, updated_by, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (tenant_id) DO UPDATE SET people = excluded.people, agents = excluded.agents, max_bytes = excluded.max_bytes,
			space_bytes = excluded.space_bytes, updated_by = excluded.updated_by, updated_at = excluded.updated_at`,
		tenant, p.People, string(p.Agents), p.MaxBytes, p.SpaceBytes, by, at)
}

// Used implements file.Repository.
func (r *Repository) Used(ctx context.Context, tenant identity.TenantID) (int64, error) {
	var used int64
	err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT coalesce(sum(size), 0)::bigint FROM files WHERE tenant_id = $1`, tenant).Scan(&used)
	return used, errx.Wrap(err, "measure files", errx.TypeInternal)
}

const columns = `id, tenant_id, owner_id, workspace_id, name, size, received, type, width, height, room_id, draft_id, message_id, created_at, expires_at`

// Create implements file.Repository.
func (r *Repository) Create(ctx context.Context, f file.File) error {
	return r.exec(ctx, "insert file", `INSERT INTO files (`+columns+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`,
		f.ID, f.Tenant, f.Owner, f.Workspace, f.Name, f.Size, f.Received, f.Type, f.Width, f.Height, f.Room, f.Draft, f.Message, f.CreatedAt, f.ExpiresAt)
}

func (r *Repository) find(ctx context.Context, tenant identity.TenantID, id identity.FileID, lock string) (file.File, error) {
	var f file.File
	err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT `+columns+` FROM files WHERE tenant_id = $1 AND id = $2`+lock, tenant, id).
		Scan(&f.ID, &f.Tenant, &f.Owner, &f.Workspace, &f.Name, &f.Size, &f.Received, &f.Type, &f.Width, &f.Height, &f.Room, &f.Draft, &f.Message, &f.CreatedAt, &f.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return f, file.NotFound()
	}
	return f, errx.Wrap(err, "find file", errx.TypeInternal)
}

// Find implements file.Repository.
func (r *Repository) Find(ctx context.Context, tenant identity.TenantID, id identity.FileID) (file.File, error) {
	return r.find(ctx, tenant, id, "")
}

// Lock implements file.Repository.
func (r *Repository) Lock(ctx context.Context, tenant identity.TenantID, id identity.FileID) (file.File, error) {
	return r.find(ctx, tenant, id, " FOR UPDATE")
}

// change is NotFound when there is nothing to change.
func (r *Repository) change(ctx context.Context, what, sql string, args ...any) error {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, sql, args...)
	if err != nil {
		return errx.Wrap(err, what, errx.TypeInternal)
	}
	if tag.RowsAffected() == 0 {
		return file.NotFound()
	}
	return nil
}

// Update implements file.Repository.
func (r *Repository) Update(ctx context.Context, f file.File) error {
	return r.change(ctx, "update file", `UPDATE files SET received = $3, type = $4, width = $5, height = $6,
		room_id = $7, draft_id = $8, message_id = $9, expires_at = $10 WHERE tenant_id = $1 AND id = $2`,
		f.Tenant, f.ID, f.Received, f.Type, f.Width, f.Height, f.Room, f.Draft, f.Message, f.ExpiresAt)
}

// Delete implements file.Repository.
func (r *Repository) Delete(ctx context.Context, tenant identity.TenantID, id identity.FileID) error {
	return r.change(ctx, "delete file", `DELETE FROM files WHERE tenant_id = $1 AND id = $2`, tenant, id)
}

func (r *Repository) ids(ctx context.Context, where string, args ...any) ([]identity.FileID, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT id FROM files WHERE tenant_id = $1 AND `+where, args...)
	if err != nil {
		return nil, errx.Wrap(err, "list files", errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[identity.FileID])
	return out, errx.Wrap(err, "list files", errx.TypeInternal)
}

// Expired implements file.Repository.
func (r *Repository) Expired(ctx context.Context, tenant identity.TenantID, now time.Time, limit int) ([]identity.FileID, error) {
	return r.ids(ctx, `expires_at <= $2 ORDER BY expires_at LIMIT $3`, tenant, now, limit)
}

// InRoom implements file.Repository.
func (r *Repository) InRoom(ctx context.Context, tenant identity.TenantID, room identity.RoomID, limit int) ([]identity.FileID, error) {
	return r.ids(ctx, `room_id = $2 LIMIT $3`, tenant, room, limit)
}
