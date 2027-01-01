package bottoolpg

import (
	"context"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/jackc/pgx/v5"
)

// CallsOf implements bottool.Repository.
func (r *Repository) CallsOf(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID) ([]bottool.Call, error) {
	return r.calls(ctx, tenant, `workspace_id = $2`, bot)
}

// CallsFor implements bottool.Repository.
func (r *Repository) CallsFor(ctx context.Context, tenant identity.TenantID, owner identity.UserID) ([]bottool.Call, error) {
	return r.calls(ctx, tenant, `owner_id = $2`, owner)
}

func (r *Repository) calls(ctx context.Context, tenant identity.TenantID, where string, of any) ([]bottool.Call, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT id, workspace_id, tool_id, owner_id, room_id, message_id, thread_id, action, arguments, state, reason, created_at, started_at
		FROM bot_tool_calls WHERE tenant_id = $1 AND `+where+` ORDER BY created_at, id`, tenant, of)
	if err != nil {
		return nil, errx.Wrap(err, "list requests of bots", errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (bottool.Call, error) {
		c := bottool.Call{Tenant: tenant}
		var thread *identity.MessageID
		var with string
		var started *time.Time
		err := row.Scan(&c.ID, &c.Bot, &c.Tool, &c.Owner, &c.Room, &c.Message, &thread, &c.Action, &with, &c.State, &c.Reason, &c.CreatedAt, &started)
		if thread != nil {
			c.Thread = *thread
		}
		if started != nil {
			c.StartedAt = started.UTC()
		}
		c.Arguments, c.CreatedAt = []byte(with), c.CreatedAt.UTC()
		return c, err
	})
	return out, errx.Wrap(err, "list requests of bots", errx.TypeInternal)
}

// AddCall implements bottool.Repository.
func (r *Repository) AddCall(ctx context.Context, c bottool.Call) error {
	var thread *identity.MessageID
	if !c.Thread.IsZero() {
		thread = &c.Thread
	}
	_, err := database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO bot_tool_calls
		(id, tenant_id, workspace_id, tool_id, owner_id, room_id, message_id, thread_id, action, arguments, state, reason, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		c.ID, c.Tenant, c.Bot, c.Tool, c.Owner, c.Room, c.Message, thread, c.Action, string(c.Arguments), c.State, c.Reason, c.CreatedAt)
	return errx.Wrap(err, "insert request of bot", errx.TypeInternal)
}

// UpdateCall implements bottool.Repository.
func (r *Repository) UpdateCall(ctx context.Context, c bottool.Call) error {
	var started *time.Time
	if !c.StartedAt.IsZero() {
		started = &c.StartedAt
	}
	return r.call(ctx, `UPDATE bot_tool_calls SET state = $3, reason = $4, started_at = $5 WHERE tenant_id = $1 AND id = $2`, c.Tenant, c.ID, c.State, c.Reason, started)
}

// DeleteCall implements bottool.Repository.
func (r *Repository) DeleteCall(ctx context.Context, tenant identity.TenantID, id identity.BotToolCallID) error {
	return r.call(ctx, `DELETE FROM bot_tool_calls WHERE tenant_id = $1 AND id = $2`, tenant, id)
}

func (r *Repository) call(ctx context.Context, sql string, args ...any) error {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, sql, args...)
	if err == nil && tag.RowsAffected() == 0 {
		return bottool.ErrNoCall()
	}
	return errx.Wrap(err, "save request of bot", errx.TypeInternal)
}
