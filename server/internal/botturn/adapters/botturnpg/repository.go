// Package botturnpg stores the turns of bots in Postgres.
package botturnpg

import (
	"context"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/botturn"
	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository implements botturn.Repository.
type Repository struct{ pool *pgxpool.Pool }

var _ botturn.Repository = (*Repository)(nil)

// New builds the repository.
func New(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

func (r *Repository) exec(ctx context.Context, what, sql string, args ...any) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, sql, args...)
	return errx.Wrap(err, what, errx.TypeInternal)
}

// Lock implements botturn.Repository.
func (r *Repository) Lock(ctx context.Context, tenant identity.TenantID) error {
	return r.exec(ctx, "lock turns of bots", `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "botturns:"+tenant.String())
}

// Turns implements botturn.Repository.
func (r *Repository) Turns(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID) ([]botturn.Turn, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT place, owner_id, state, run, minutes, until, ended, note, revision
		FROM bot_turns WHERE tenant_id = $1 AND workspace_id = $2 ORDER BY place`, tenant, bot)
	if err != nil {
		return nil, errx.Wrap(err, "list turns of bot", errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (botturn.Turn, error) {
		t := botturn.Turn{Tenant: tenant, Bot: bot}
		var until *time.Time
		err := row.Scan(&t.Place, &t.Owner, &t.State, &t.Run, &t.Minutes, &until, &t.Ended, &t.Note, &t.Revision)
		if until != nil {
			t.Until = until.UTC()
		}
		return t, err
	})
	return out, errx.Wrap(err, "list turns of bot", errx.TypeInternal)
}

// SaveTurn implements botturn.Repository.
func (r *Repository) SaveTurn(ctx context.Context, t botturn.Turn) error {
	var until *time.Time
	if !t.Until.IsZero() {
		until = &t.Until
	}
	return r.exec(ctx, "save turn of bot", `INSERT INTO bot_turns (tenant_id, workspace_id, place, owner_id, state, run, minutes, until, ended, note, revision)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		ON CONFLICT (workspace_id, place) DO UPDATE SET owner_id = EXCLUDED.owner_id, state = EXCLUDED.state, run = EXCLUDED.run, minutes = EXCLUDED.minutes,
			until = EXCLUDED.until, ended = EXCLUDED.ended, note = EXCLUDED.note, revision = EXCLUDED.revision
		WHERE bot_turns.tenant_id = EXCLUDED.tenant_id`,
		t.Tenant, t.Bot, t.Place, t.Owner, t.State, t.Run, t.Minutes, until, t.Ended, t.Note, t.Revision)
}

// AsksOf implements botturn.Repository.
func (r *Repository) AsksOf(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID) ([]botturn.Ask, error) {
	return r.asks(ctx, tenant, `workspace_id = $2`, bot)
}

// AsksFor implements botturn.Repository.
func (r *Repository) AsksFor(ctx context.Context, tenant identity.TenantID, owner identity.UserID) ([]botturn.Ask, error) {
	return r.asks(ctx, tenant, `owner_id = $2`, owner)
}

func (r *Repository) asks(ctx context.Context, tenant identity.TenantID, where string, of any) ([]botturn.Ask, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT id, workspace_id, place, owner_id, room_id, message_id, thread_id, body, answer, note, created_at
		FROM bot_asks WHERE tenant_id = $1 AND `+where+` ORDER BY created_at, id`, tenant, of)
	if err != nil {
		return nil, errx.Wrap(err, "list what bots need", errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (botturn.Ask, error) {
		a := botturn.Ask{Tenant: tenant}
		var thread *identity.MessageID
		err := row.Scan(&a.ID, &a.Bot, &a.Place, &a.Owner, &a.Room, &a.Message, &thread, &a.Text, &a.Answer, &a.Note, &a.CreatedAt)
		if thread != nil {
			a.Thread = *thread
		}
		a.CreatedAt = a.CreatedAt.UTC()
		return a, err
	})
	return out, errx.Wrap(err, "list what bots need", errx.TypeInternal)
}

// SaveAsk implements botturn.Repository.
func (r *Repository) SaveAsk(ctx context.Context, a botturn.Ask) error {
	var thread *identity.MessageID
	if !a.Thread.IsZero() {
		thread = &a.Thread
	}
	return r.exec(ctx, "save what a bot needs", `INSERT INTO bot_asks (id, tenant_id, workspace_id, place, owner_id, room_id, message_id, thread_id, body, answer, note, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		ON CONFLICT (id) DO UPDATE SET answer = EXCLUDED.answer, note = EXCLUDED.note WHERE bot_asks.tenant_id = EXCLUDED.tenant_id`,
		a.ID, a.Tenant, a.Bot, a.Place, a.Owner, a.Room, a.Message, thread, a.Text, a.Answer, a.Note, a.CreatedAt)
}

// DeleteAsk implements botturn.Repository.
func (r *Repository) DeleteAsk(ctx context.Context, tenant identity.TenantID, id identity.BotAskID) error {
	return r.exec(ctx, "delete what a bot needs", `DELETE FROM bot_asks WHERE tenant_id = $1 AND id = $2`, tenant, id)
}

// DeleteBot implements botturn.Repository.
func (r *Repository) DeleteBot(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID) error {
	if err := r.exec(ctx, "delete what a bot needs", `DELETE FROM bot_asks WHERE tenant_id = $1 AND workspace_id = $2`, tenant, bot); err != nil {
		return err
	}
	return r.exec(ctx, "delete turns of bot", `DELETE FROM bot_turns WHERE tenant_id = $1 AND workspace_id = $2`, tenant, bot)
}

// DeleteOwner implements botturn.Repository.
func (r *Repository) DeleteOwner(ctx context.Context, tenant identity.TenantID, owner identity.UserID, bot identity.WorkspaceID) error {
	if err := r.exec(ctx, "delete what a bot needs", `DELETE FROM bot_asks WHERE tenant_id = $1 AND workspace_id = $2 AND owner_id = $3`, tenant, bot, owner); err != nil {
		return err
	}
	return r.exec(ctx, "delete turns of bot", `DELETE FROM bot_turns WHERE tenant_id = $1 AND workspace_id = $2 AND owner_id = $3`, tenant, bot, owner)
}

// DeleteRoom implements botturn.Repository.
func (r *Repository) DeleteRoom(ctx context.Context, tenant identity.TenantID, room identity.RoomID, bot identity.WorkspaceID) error {
	return r.exec(ctx, "delete what a bot needs", `DELETE FROM bot_asks WHERE tenant_id = $1 AND room_id = $2 AND workspace_id = $3`, tenant, room, bot)
}
