// Package botrunpg is the Postgres adapter of botrun.Repository.
package botrunpg

import (
	"context"
	"errors"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/botrun"
	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository implements botrun.Repository.
type Repository struct{ pool *pgxpool.Pool }

var _ botrun.Repository = (*Repository)(nil)

// New returns a Repository over pool.
func New(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

func (r *Repository) exec(ctx context.Context, what, sql string, args ...any) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, sql, args...)
	return errx.Wrap(err, what, errx.TypeInternal)
}

const selectRun = `SELECT workspace_id, is_on, restarts, wipes, key_ids, updated_at, reported_state, reported_detail, reported_serving, reported_up,
	reported_revision, reported_restarts, reported_wipes, reported_at, handed_over_at, runner_id, left_ids FROM bot_runs WHERE tenant_id = $1`

func scan(row pgx.Row, tenant identity.TenantID) (botrun.Run, error) {
	r := botrun.Run{Tenant: tenant}
	var at, handedOver *time.Time
	err := row.Scan(&r.Workspace, &r.On, &r.Restarts, &r.Wipes, &r.Keys, &r.UpdatedAt, &r.Report.State, &r.Report.Detail, &r.Report.Serving, &r.Report.Up,
		&r.Report.Revision, &r.Report.Restarts, &r.Report.Wipes, &at, &handedOver, &r.Runner, &r.Left)
	if len(r.Keys) == 0 {
		r.Keys = nil
	}
	if len(r.Left) == 0 {
		r.Left = nil
	}
	r.UpdatedAt = r.UpdatedAt.UTC()
	if at != nil {
		r.Report.At = at.UTC()
	}
	if handedOver != nil {
		r.HandedOverAt = handedOver.UTC()
	}
	return r, err
}

// Lock implements botrun.Repository. It holds the bot also when it has no row.
func (r *Repository) Lock(ctx context.Context, tenant identity.TenantID, workspace identity.WorkspaceID) (botrun.Run, error) {
	if err := r.exec(ctx, "lock bot run", `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "botrun:"+workspace.String()); err != nil {
		return botrun.Run{}, err
	}
	return r.Find(ctx, tenant, workspace)
}

// Find implements botrun.Repository.
func (r *Repository) Find(ctx context.Context, tenant identity.TenantID, workspace identity.WorkspaceID) (botrun.Run, error) {
	found, err := scan(database.Q(ctx, r.pool).QueryRow(ctx, selectRun+` AND workspace_id = $2`, tenant, workspace), tenant)
	if errors.Is(err, pgx.ErrNoRows) {
		return botrun.Run{Tenant: tenant, Workspace: workspace}, nil
	}
	return found, errx.Wrap(err, "find bot run", errx.TypeInternal)
}

// Update implements botrun.Repository.
func (r *Repository) Update(ctx context.Context, x botrun.Run) error {
	var at, handedOver *time.Time
	if !x.Report.At.IsZero() {
		at = &x.Report.At
	}
	if !x.HandedOverAt.IsZero() {
		handedOver = &x.HandedOverAt
	}
	return r.exec(ctx, "save bot run", `INSERT INTO bot_runs (workspace_id, tenant_id, is_on, restarts, wipes, key_ids, updated_at,
			reported_state, reported_detail, reported_serving, reported_up, reported_revision, reported_restarts, reported_wipes, reported_at, handed_over_at,
			runner_id, left_ids)
		VALUES ($1,$2,$3,$4,$5,$6::uuid[],$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18::uuid[])
		ON CONFLICT (workspace_id) DO UPDATE SET is_on = EXCLUDED.is_on, restarts = EXCLUDED.restarts, wipes = EXCLUDED.wipes, key_ids = EXCLUDED.key_ids,
			updated_at = EXCLUDED.updated_at, reported_state = EXCLUDED.reported_state, reported_detail = EXCLUDED.reported_detail,
			reported_serving = EXCLUDED.reported_serving, reported_up = EXCLUDED.reported_up, reported_revision = EXCLUDED.reported_revision,
			reported_restarts = EXCLUDED.reported_restarts, reported_wipes = EXCLUDED.reported_wipes, reported_at = EXCLUDED.reported_at,
			handed_over_at = EXCLUDED.handed_over_at, runner_id = EXCLUDED.runner_id, left_ids = EXCLUDED.left_ids`,
		x.Workspace, x.Tenant, x.On, x.Restarts, x.Wipes, identity.Strings(x.Keys), x.UpdatedAt,
		x.Report.State, x.Report.Detail, x.Report.Serving, x.Report.Up, x.Report.Revision, x.Report.Restarts, x.Report.Wipes, at, handedOver, x.Runner, identity.Strings(x.Left))
}

// Delete implements botrun.Repository.
func (r *Repository) Delete(ctx context.Context, tenant identity.TenantID, workspace identity.WorkspaceID) error {
	return r.exec(ctx, "delete bot run", `DELETE FROM bot_runs WHERE tenant_id = $1 AND workspace_id = $2`, tenant, workspace)
}

// List implements botrun.Repository.
func (r *Repository) List(ctx context.Context, tenant identity.TenantID) ([]botrun.Run, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, selectRun+` ORDER BY workspace_id`, tenant)
	if err != nil {
		return nil, errx.Wrap(err, "list bot runs", errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (botrun.Run, error) { return scan(row, tenant) })
	return out, errx.Wrap(err, "list bot runs", errx.TypeInternal)
}

// Runners implements botrun.Repository.
func (r *Repository) Runners(ctx context.Context, tenant identity.TenantID) ([]botrun.Runner, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT id, added_by, name, hint, hash, created_at, seen_at, version, memory_mb, cpus
		FROM bot_runners WHERE tenant_id = $1 ORDER BY created_at, id`, tenant)
	if err != nil {
		return nil, errx.Wrap(err, "list bot runners", errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (botrun.Runner, error) {
		x := botrun.Runner{Tenant: tenant}
		err := row.Scan(&x.ID, &x.By, &x.Name, &x.Hint, &x.Hash, &x.CreatedAt, &x.SeenAt, &x.Machine.Version, &x.Machine.MemoryMB, &x.Machine.CPUs)
		x.CreatedAt = x.CreatedAt.UTC()
		if x.SeenAt != nil {
			at := x.SeenAt.UTC()
			x.SeenAt = &at
		}
		return x, err
	})
	return out, errx.Wrap(err, "list bot runners", errx.TypeInternal)
}

// LockRunners implements botrun.Repository. It holds them also when there are
// none.
func (r *Repository) LockRunners(ctx context.Context, tenant identity.TenantID) ([]botrun.Runner, error) {
	if err := r.exec(ctx, "lock bot runners", `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "botrunners:"+tenant.String()); err != nil {
		return nil, err
	}
	return r.Runners(ctx, tenant)
}

// SetRunner implements botrun.Repository.
func (r *Repository) SetRunner(ctx context.Context, x botrun.Runner) error {
	return r.exec(ctx, "save bot runner", `INSERT INTO bot_runners (tenant_id, id, added_by, name, hint, hash, created_at, seen_at, version, memory_mb, cpus)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, hint = EXCLUDED.hint, hash = EXCLUDED.hash, seen_at = EXCLUDED.seen_at,
			version = EXCLUDED.version, memory_mb = EXCLUDED.memory_mb, cpus = EXCLUDED.cpus WHERE bot_runners.tenant_id = EXCLUDED.tenant_id`,
		x.Tenant, x.ID, x.By, x.Name, x.Hint, x.Hash, x.CreatedAt, x.SeenAt, x.Machine.Version, x.Machine.MemoryMB, x.Machine.CPUs)
}

// DropRunner implements botrun.Repository.
func (r *Repository) DropRunner(ctx context.Context, tenant identity.TenantID, id identity.BotRunnerID) error {
	return r.exec(ctx, "delete bot runner", `DELETE FROM bot_runners WHERE tenant_id = $1 AND id = $2`, tenant, id)
}

// Seen implements botrun.Repository.
func (r *Repository) Seen(ctx context.Context, tenant identity.TenantID, id identity.BotRunnerID, m botrun.Machine, at time.Time) error {
	return r.exec(ctx, "note bot runner", `UPDATE bot_runners SET seen_at = $3, version = $4, memory_mb = $5, cpus = $6 WHERE tenant_id = $1 AND id = $2`,
		tenant, id, at, m.Version, m.MemoryMB, m.CPUs)
}
