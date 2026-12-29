// Package schedulepg is the Postgres adapter of schedule.Repository.
package schedulepg

import (
	"context"
	"errors"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/schedule"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository stores schedules in the schedules table.
type Repository struct{ pool *pgxpool.Pool }

var (
	_ schedule.Repository = (*Repository)(nil)
	_ schedule.Finder     = (*Repository)(nil)
)

// New returns a Repository over pool.
func New(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

const selectSchedule = `SELECT id, tenant_id, room_id, user_id, body, zone, clock, day, weekdays, next_at, claimed_until, stopped_at, created_at
	FROM schedules WHERE tenant_id = $1`

func scan(row pgx.CollectableRow) (schedule.Schedule, error) {
	var s schedule.Schedule
	var days []int16
	err := row.Scan(&s.ID, &s.Tenant, &s.Room, &s.User, &s.Body, &s.When.Zone, &s.When.Clock, &s.When.Day, &days,
		&s.NextAt, &s.ClaimedUntil, &s.StoppedAt, &s.CreatedAt)
	for _, d := range days {
		s.When.Days = append(s.When.Days, time.Weekday(d))
	}
	return s, err
}

func (r *Repository) exec(ctx context.Context, what, sql string, args ...any) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, sql, args...)
	return errx.Wrap(err, what, errx.TypeInternal)
}

// Create implements schedule.Repository.
func (r *Repository) Create(ctx context.Context, s schedule.Schedule) error {
	days := []int16{}
	for _, d := range s.When.Days {
		days = append(days, int16(d))
	}
	return r.exec(ctx, "insert schedule", `INSERT INTO schedules
		(id, tenant_id, room_id, user_id, body, zone, clock, day, weekdays, next_at, claimed_until, stopped_at, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		s.ID, s.Tenant, s.Room, s.User, s.Body, s.When.Zone, s.When.Clock, s.When.Day, days, s.NextAt, s.ClaimedUntil, s.StoppedAt, s.CreatedAt)
}

// Lock implements schedule.Repository.
func (r *Repository) Lock(ctx context.Context, tenant identity.TenantID, id identity.ScheduleID) (schedule.Schedule, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, selectSchedule+` AND id = $2 FOR UPDATE`, tenant, id)
	if err != nil {
		return schedule.Schedule{}, errx.Wrap(err, "lock schedule", errx.TypeInternal)
	}
	s, err := pgx.CollectExactlyOneRow(rows, scan)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, errx.NotFound("scheduled message not found")
	}
	return s, errx.Wrap(err, "lock schedule", errx.TypeInternal)
}

// Update implements schedule.Repository.
func (r *Repository) Update(ctx context.Context, s schedule.Schedule) error {
	return r.exec(ctx, "update schedule", `UPDATE schedules SET next_at = $3, claimed_until = $4, stopped_at = $5 WHERE tenant_id = $1 AND id = $2`,
		s.Tenant, s.ID, s.NextAt, s.ClaimedUntil, s.StoppedAt)
}

// Delete implements schedule.Repository.
func (r *Repository) Delete(ctx context.Context, tenant identity.TenantID, id identity.ScheduleID) error {
	return r.exec(ctx, "delete schedule", `DELETE FROM schedules WHERE tenant_id = $1 AND id = $2`, tenant, id)
}

// List implements schedule.Repository.
func (r *Repository) List(ctx context.Context, tenant identity.TenantID, in identity.RoomID, user identity.UserID, page query.Pagination) (query.Paginated[schedule.Schedule], error) {
	page = page.Normalize()
	out := query.Paginated[schedule.Schedule]{Items: []schedule.Schedule{}}
	out.Page.Limit, out.Page.Offset = page.Limit, page.Offset
	if err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT count(*) FROM schedules WHERE tenant_id = $1 AND room_id = $2 AND user_id = $3`,
		tenant, in, user).Scan(&out.Page.Total); err != nil {
		return out, errx.Wrap(err, "count schedules", errx.TypeInternal)
	}
	rows, err := database.Q(ctx, r.pool).Query(ctx, selectSchedule+` AND room_id = $2 AND user_id = $3 ORDER BY next_at, id LIMIT $4 OFFSET $5`,
		tenant, in, user, page.Limit, page.Offset)
	if err != nil {
		return out, errx.Wrap(err, "list schedules", errx.TypeInternal)
	}
	out.Items, err = pgx.CollectRows(rows, scan)
	return out, errx.Wrap(err, "list schedules", errx.TypeInternal)
}

// Due implements schedule.Finder.
func (r *Repository) Due(ctx context.Context, now time.Time, limit int) ([]schedule.Due, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT tenant_id, id FROM schedules
		WHERE stopped_at IS NULL AND next_at <= $1 AND (claimed_until IS NULL OR claimed_until <= $1) ORDER BY coalesce(claimed_until, next_at), id LIMIT $2`, now, limit)
	if err != nil {
		return nil, errx.Wrap(err, "find due schedules", errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[schedule.Due])
	return out, errx.Wrap(err, "find due schedules", errx.TypeInternal)
}
