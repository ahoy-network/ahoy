// Package agentsessionpg is the Postgres adapter of agentsession.Repository.
package agentsessionpg

import (
	"context"
	"errors"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/agentsession"
	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository stores sessions in the agent_sessions table.
type Repository struct{ pool *pgxpool.Pool }

var _ agentsession.Store = (*Repository)(nil)

// New returns a Repository over pool.
func New(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

const (
	columns = `tenant_id, workspace_id, owner_id, session_id, machine_id, key_id, app_id, tool, state, attached_at, expires_at, place, steers`
	// isCredential takes the machine, the key and the app.
	isCredential = `machine_id IS NOT DISTINCT FROM $1 AND key_id IS NOT DISTINCT FROM $2 AND app_id IS NOT DISTINCT FROM $3`
	// isRef takes the same, the session and the tenant.
	isRef = isCredential + ` AND session_id = $4 AND tenant_id = $5`
)

func scan(row pgx.CollectableRow) (agentsession.Session, error) {
	var s agentsession.Session
	err := row.Scan(&s.Tenant, &s.Workspace, &s.Owner, &s.ID, &s.Credential.Machine, &s.Credential.Key, &s.Credential.App, &s.Tool, &s.State, &s.AttachedAt, &s.ExpiresAt, &s.Place, &s.Steers)
	return s, err
}

// Lock implements agentsession.Repository. The lock belongs to no row, because
// the owner may have no session yet.
func (r *Repository) Lock(ctx context.Context, _ identity.TenantID, owner identity.UserID) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`,
		"agentsession:"+owner.String())
	return errx.Wrap(err, "lock agent sessions", errx.TypeInternal)
}

// Find implements agentsession.Finder.
func (r *Repository) Find(ctx context.Context, ref agentsession.Ref) (agentsession.Session, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT `+columns+` FROM agent_sessions WHERE `+isCredential+` AND session_id = $4`,
		ref.Credential.Machine, ref.Credential.Key, ref.Credential.App, ref.ID)
	if err != nil {
		return agentsession.Session{}, errx.Wrap(err, "find agent session", errx.TypeInternal)
	}
	s, err := pgx.CollectExactlyOneRow(rows, scan)
	if errors.Is(err, pgx.ErrNoRows) {
		return agentsession.Session{}, errx.NotFound("this session is in no workspace")
	}
	return s, errx.Wrap(err, "find agent session", errx.TypeInternal)
}

// FindByCredential implements agentsession.Finder.
func (r *Repository) FindByCredential(ctx context.Context, c agentsession.Credential) ([]agentsession.Session, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT `+columns+` FROM agent_sessions WHERE `+isCredential, c.Machine, c.Key, c.App)
	if err != nil {
		return nil, errx.Wrap(err, "find agent sessions", errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, scan)
	return out, errx.Wrap(err, "find agent sessions", errx.TypeInternal)
}

// List implements agentsession.Repository.
func (r *Repository) List(ctx context.Context, tenant identity.TenantID, owner identity.UserID) ([]agentsession.Session, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT `+columns+` FROM agent_sessions
		WHERE tenant_id = $1 AND owner_id = $2 ORDER BY attached_at DESC, workspace_id, place`, tenant, owner)
	if err != nil {
		return nil, errx.Wrap(err, "list agent sessions", errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, scan)
	return out, errx.Wrap(err, "list agent sessions", errx.TypeInternal)
}

// FindMany implements agentsession.Repository.
func (r *Repository) FindMany(ctx context.Context, tenant identity.TenantID, workspaces []identity.WorkspaceID) ([]agentsession.Session, error) {
	if len(workspaces) == 0 {
		return []agentsession.Session{}, nil
	}
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT `+columns+` FROM agent_sessions
		WHERE tenant_id = $1 AND workspace_id = ANY($2::uuid[])`, tenant, identity.Strings(workspaces))
	if err != nil {
		return nil, errx.Wrap(err, "find agent sessions", errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, scan)
	return out, errx.Wrap(err, "find agent sessions", errx.TypeInternal)
}

// Add implements agentsession.Repository.
func (r *Repository) Add(ctx context.Context, s agentsession.Session) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO agent_sessions (`+columns+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		s.Tenant, s.Workspace, s.Owner, s.ID, s.Credential.Machine, s.Credential.Key, s.Credential.App, s.Tool, s.State, s.AttachedAt, s.ExpiresAt, s.Place, s.Steers)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return errx.Conflict("the workspace or the session is taken")
	}
	if errors.As(err, &pgErr) && pgErr.Code == "23503" { // deleted meanwhile
		return errx.NotFound("workspace not found")
	}
	return errx.Wrap(err, "insert agent session", errx.TypeInternal)
}

// Remove implements agentsession.Repository.
func (r *Repository) Remove(ctx context.Context, s agentsession.Session) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `WITH gone AS (DELETE FROM agent_sessions WHERE `+isRef+` RETURNING tenant_id, workspace_id)
		INSERT INTO agent_last_seen (tenant_id, workspace_id, seen_at) SELECT tenant_id, workspace_id, $6::timestamptz FROM gone
		ON CONFLICT (tenant_id, workspace_id) DO UPDATE SET seen_at = greatest(agent_last_seen.seen_at, excluded.seen_at)`,
		s.Credential.Machine, s.Credential.Key, s.Credential.App, s.ID, s.Tenant, s.LastSeen())
	return errx.Wrap(err, "delete agent session", errx.TypeInternal)
}

// LastSeen implements agentsession.Repository.
func (r *Repository) LastSeen(ctx context.Context, tenant identity.TenantID, workspaces []identity.WorkspaceID) (map[identity.WorkspaceID]time.Time, error) {
	out := map[identity.WorkspaceID]time.Time{}
	if len(workspaces) == 0 {
		return out, nil
	}
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT workspace_id, seen_at FROM agent_last_seen
		WHERE tenant_id = $1 AND workspace_id = ANY($2::uuid[])`, tenant, identity.Strings(workspaces))
	if err != nil {
		return nil, errx.Wrap(err, "find when agents were last seen", errx.TypeInternal)
	}
	var (
		id   identity.WorkspaceID
		seen time.Time
	)
	_, err = pgx.ForEachRow(rows, []any{&id, &seen}, func() error {
		out[id] = seen
		return nil
	})
	return out, errx.Wrap(err, "find when agents were last seen", errx.TypeInternal)
}

// Renew implements agentsession.Repository.
func (r *Repository) Renew(ctx context.Context, tenant identity.TenantID, ref agentsession.Ref, until time.Time) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE agent_sessions SET expires_at = $6 WHERE `+isRef+` AND expires_at < $6`,
		ref.Credential.Machine, ref.Credential.Key, ref.Credential.App, ref.ID, tenant, until)
	return errx.Wrap(err, "renew agent session", errx.TypeInternal)
}

// SetTold implements agentsession.Repository.
func (r *Repository) SetTold(ctx context.Context, tenant identity.TenantID, ref agentsession.Ref, told agentsession.Told) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE agent_sessions SET state = $6, steers = $7 WHERE `+isRef,
		ref.Credential.Machine, ref.Credential.Key, ref.Credential.App, ref.ID, tenant, told.State, told.Steers)
	return errx.Wrap(err, "set the state of an agent session", errx.TypeInternal)
}
