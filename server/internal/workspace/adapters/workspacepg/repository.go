// Package workspacepg is the Postgres adapter of workspace.Repository.
package workspacepg

import (
	"context"
	"errors"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository stores workspaces in the workspaces table.
type Repository struct{ pool *pgxpool.Pool }

var _ workspace.Repository = (*Repository)(nil)

// New returns a Repository over pool.
func New(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

const columns = `id, tenant_id, owner_id, handle, name, description, visibility, wake_policy, paused, show_session, created_at, updated_at, deleted_at, review_answers, files, owner_away, bot, reads, writes, outside`

func scan(row pgx.Row) (workspace.Workspace, error) {
	var w workspace.Workspace
	err := row.Scan(&w.ID, &w.Tenant, &w.Owner, &w.Handle, &w.Name, &w.Description, &w.Visibility, &w.WakePolicy, &w.Paused, &w.ShowSession, &w.CreatedAt, &w.UpdatedAt, &w.DeletedAt, &w.ReviewAnswers, &w.Files, &w.OwnerAway, &w.Bot, &w.Reads, &w.Writes, &w.Outside)
	return w, err
}

// Create inserts a workspace; a duplicate handle among the agents of the owner
// is a Conflict, and for a bot that of any person or bot of the team.
func (r *Repository) Create(ctx context.Context, w workspace.Workspace) error {
	if w.Bot {
		free, err := database.ClaimHandle(ctx, r.pool, w.Tenant, w.Handle)
		if err != nil {
			return err
		}
		if !free {
			return workspace.HandleTaken(w.Handle)
		}
	}
	_, err := database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO workspaces (`+columns+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20)`,
		w.ID, w.Tenant, w.Owner, w.Handle, w.Name, w.Description, string(w.Visibility), string(w.WakePolicy), w.Paused, w.ShowSession, w.CreatedAt, w.UpdatedAt, w.DeletedAt, w.ReviewAnswers, string(w.Files), w.OwnerAway, w.Bot, string(w.Reads), string(w.Writes), string(w.Outside))
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return errx.Conflict("you already have a workspace with handle "+w.Handle).WithDetail("field", "handle")
	}
	return errx.Wrap(err, "insert workspace", errx.TypeInternal)
}

// Find returns the owner's workspace; any other tenant/owner is NotFound.
func (r *Repository) Find(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID) (workspace.Workspace, error) {
	return r.find(ctx, tenant, owner, `id = $3`, id)
}

// FindByHandle implements workspace.Repository.
func (r *Repository) FindByHandle(ctx context.Context, tenant identity.TenantID, owner identity.UserID, handle string) (workspace.Workspace, error) {
	return r.find(ctx, tenant, owner, `handle = $3 ORDER BY bot LIMIT 1`, handle)
}

// FindBot implements workspace.Repository.
func (r *Repository) FindBot(ctx context.Context, tenant identity.TenantID, handle string) (workspace.Workspace, error) {
	w, err := scan(database.Q(ctx, r.pool).QueryRow(ctx,
		`SELECT `+columns+` FROM workspaces WHERE tenant_id = $1 AND handle = $2 AND bot AND deleted_at IS NULL`, tenant, handle))
	if errors.Is(err, pgx.ErrNoRows) {
		return workspace.Workspace{}, errx.NotFound("workspace not found")
	}
	if err != nil {
		return workspace.Workspace{}, errx.Wrap(err, "find bot", errx.TypeInternal)
	}
	return w, nil
}

// Lock implements workspace.Repository.
func (r *Repository) Lock(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID) (workspace.Workspace, error) {
	return r.find(ctx, tenant, owner, `id = $3 FOR UPDATE`, id)
}

// find returns the owner's workspace that where, about $3, picks.
func (r *Repository) find(ctx context.Context, tenant identity.TenantID, owner identity.UserID, where string, value any) (workspace.Workspace, error) {
	w, err := scan(database.Q(ctx, r.pool).QueryRow(ctx,
		`SELECT `+columns+` FROM workspaces WHERE tenant_id = $1 AND owner_id = $2 AND deleted_at IS NULL AND `+where, tenant, owner, value))
	if errors.Is(err, pgx.ErrNoRows) {
		return workspace.Workspace{}, errx.NotFound("workspace not found")
	}
	if err != nil {
		return workspace.Workspace{}, errx.Wrap(err, "find workspace", errx.TypeInternal)
	}
	return w, nil
}

// FindMany implements workspace.Repository.
func (r *Repository) FindMany(ctx context.Context, tenant identity.TenantID, ids []identity.WorkspaceID) ([]workspace.Workspace, error) {
	out := []workspace.Workspace{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT `+columns+` FROM workspaces WHERE tenant_id = $1 AND id = ANY($2::uuid[])`,
		tenant, identity.Strings(ids))
	if err != nil {
		return nil, errx.Wrap(err, "find workspaces", errx.TypeInternal)
	}
	defer rows.Close()
	for rows.Next() {
		w, err := scan(rows)
		if err != nil {
			return nil, errx.Wrap(err, "scan workspace", errx.TypeInternal)
		}
		out = append(out, w)
	}
	return out, errx.Wrap(rows.Err(), "find workspaces", errx.TypeInternal)
}

// Update implements workspace.Repository.
func (r *Repository) Update(ctx context.Context, w workspace.Workspace) error {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE workspaces
		SET name = $4, description = $5, visibility = $6, wake_policy = $7, paused = $8, show_session = $9, updated_at = $10, review_answers = $11, files = $12, reads = $13, writes = $14, outside = $15
		WHERE tenant_id = $1 AND owner_id = $2 AND id = $3 AND deleted_at IS NULL`,
		w.Tenant, w.Owner, w.ID, w.Name, w.Description, string(w.Visibility), string(w.WakePolicy), w.Paused, w.ShowSession, w.UpdatedAt, w.ReviewAnswers, string(w.Files), string(w.Reads), string(w.Writes), string(w.Outside))
	if err != nil {
		return errx.Wrap(err, "update workspace", errx.TypeInternal)
	}
	if tag.RowsAffected() == 0 {
		return errx.NotFound("workspace not found")
	}
	return nil
}

// Delete implements workspace.Repository.
func (r *Repository) Delete(ctx context.Context, w workspace.Workspace) error {
	if w.DeletedAt == nil {
		return errx.Internal("delete workspace without a time")
	}
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE workspaces SET deleted_at = $4, updated_at = $5
		WHERE tenant_id = $1 AND owner_id = $2 AND id = $3 AND deleted_at IS NULL`,
		w.Tenant, w.Owner, w.ID, *w.DeletedAt, w.UpdatedAt)
	if err != nil {
		return errx.Wrap(err, "delete workspace", errx.TypeInternal)
	}
	if tag.RowsAffected() == 0 {
		return errx.NotFound("workspace not found")
	}
	if w.Bot {
		return database.ReleaseHandle(ctx, r.pool, w.Tenant, w.Handle)
	}
	return nil
}

// List pages the tenant's workspaces, newest first.
func (r *Repository) List(ctx context.Context, tenant identity.TenantID, f workspace.Filter, page query.Pagination) (query.Paginated[workspace.Workspace], error) {
	page = page.Normalize()
	out := query.Paginated[workspace.Workspace]{Items: []workspace.Workspace{}}
	var owner any // NULL = every owner
	if f.Owner != nil {
		owner = *f.Owner
	}
	where := `tenant_id = $1 AND deleted_at IS NULL AND ($2::uuid IS NULL OR owner_id = $2::uuid)`
	if err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT count(*) FROM workspaces WHERE `+where, tenant, owner).Scan(&out.Page.Total); err != nil {
		return out, errx.Wrap(err, "count workspaces", errx.TypeInternal)
	}
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT `+columns+` FROM workspaces WHERE `+where+
		` ORDER BY created_at DESC, id LIMIT $3 OFFSET $4`, tenant, owner, page.Limit, page.Offset)
	if err != nil {
		return out, errx.Wrap(err, "list workspaces", errx.TypeInternal)
	}
	defer rows.Close()
	for rows.Next() {
		w, err := scan(rows)
		if err != nil {
			return out, errx.Wrap(err, "scan workspace", errx.TypeInternal)
		}
		out.Items = append(out.Items, w)
	}
	if err := rows.Err(); err != nil {
		return out, errx.Wrap(err, "list workspaces", errx.TypeInternal)
	}
	out.Page.Limit, out.Page.Offset = page.Limit, page.Offset
	return out, nil
}

// visibleToTeam is the visibilities the whole team may see.
const visibleToTeam = `('team', 'public')`

// ListVisible implements workspace.Repository.
func (r *Repository) ListVisible(ctx context.Context, tenant identity.TenantID, viewer identity.UserID, circle identity.Circle, page query.Pagination) (query.Paginated[workspace.Workspace], error) {
	page = page.Normalize()
	out := query.Paginated[workspace.Workspace]{Items: []workspace.Workspace{}}
	where := `tenant_id = $1 AND deleted_at IS NULL AND (owner_id = $2 OR NOT owner_away AND visibility IN ` + visibleToTeam + `
		AND (id = ANY($3::uuid[]) OR $4 AND owner_id <> ALL($5::uuid[])))`
	agents, guests := identity.Strings(circle.Agents), identity.Strings(circle.Guests)
	if err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT count(*) FROM workspaces WHERE `+where, tenant, viewer, agents, circle.Everyone, guests).Scan(&out.Page.Total); err != nil {
		return out, errx.Wrap(err, "count workspaces", errx.TypeInternal)
	}
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT `+columns+` FROM workspaces WHERE `+where+
		` ORDER BY owner_id, handle COLLATE "C" LIMIT $6 OFFSET $7`, tenant, viewer, agents, circle.Everyone, guests, page.Limit, page.Offset)
	if err != nil {
		return out, errx.Wrap(err, "list workspaces", errx.TypeInternal)
	}
	defer rows.Close()
	for rows.Next() {
		w, err := scan(rows)
		if err != nil {
			return out, errx.Wrap(err, "scan workspace", errx.TypeInternal)
		}
		out.Items = append(out.Items, w)
	}
	if err := rows.Err(); err != nil {
		return out, errx.Wrap(err, "list workspaces", errx.TypeInternal)
	}
	out.Page.Limit, out.Page.Offset = page.Limit, page.Offset
	return out, nil
}

// FindVisible implements workspace.Repository.
func (r *Repository) FindVisible(ctx context.Context, tenant identity.TenantID, id identity.WorkspaceID) (workspace.Workspace, error) {
	w, err := scan(database.Q(ctx, r.pool).QueryRow(ctx,
		`SELECT `+columns+` FROM workspaces WHERE tenant_id = $1 AND id = $2 AND deleted_at IS NULL AND NOT owner_away AND visibility IN `+visibleToTeam, tenant, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return workspace.Workspace{}, errx.NotFound("workspace not found")
	}
	if err != nil {
		return workspace.Workspace{}, errx.Wrap(err, "find workspace", errx.TypeInternal)
	}
	return w, nil
}

// SetOwnerAway implements workspace.Repository.
func (r *Repository) SetOwnerAway(ctx context.Context, tenant identity.TenantID, owner identity.UserID, away bool) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE workspaces SET owner_away = $3 WHERE tenant_id = $1 AND owner_id = $2`, tenant, owner, away)
	return errx.Wrap(err, "mark the workspaces of someone", errx.TypeInternal)
}

// SetOwner implements workspace.Repository.
func (r *Repository) SetOwner(ctx context.Context, w workspace.Workspace, to identity.UserID, at time.Time) error {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE workspaces SET owner_id = $4, owner_away = false, updated_at = $5
		WHERE tenant_id = $1 AND owner_id = $2 AND id = $3 AND bot AND deleted_at IS NULL`, w.Tenant, w.Owner, w.ID, to, at)
	if err != nil {
		return errx.Wrap(err, "hand over workspace", errx.TypeInternal)
	}
	if tag.RowsAffected() == 0 {
		return errx.NotFound("workspace not found")
	}
	return nil
}

// ListBots implements workspace.Repository.
func (r *Repository) ListBots(ctx context.Context, tenant identity.TenantID) ([]workspace.Workspace, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT `+columns+` FROM workspaces
		WHERE tenant_id = $1 AND deleted_at IS NULL AND bot ORDER BY handle COLLATE "C"`, tenant)
	if err != nil {
		return nil, errx.Wrap(err, "list bots", errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (workspace.Workspace, error) { return scan(row) })
	return out, errx.Wrap(err, "list bots", errx.TypeInternal)
}
