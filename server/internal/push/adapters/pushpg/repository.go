// Package pushpg is the Postgres adapter of push.Repository and push.Finder.
package pushpg

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/push"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository stores devices with their address sealed.
type Repository struct {
	pool *pgxpool.Pool
	box  *secretbox.Box
}

var (
	_ push.Repository = (*Repository)(nil)
	_ push.Finder     = (*Repository)(nil)
)

// New returns a Repository over pool.
func New(pool *pgxpool.Pool, box *secretbox.Box) *Repository {
	return &Repository{pool: pool, box: box}
}

func (r *Repository) exec(ctx context.Context, what, sql string, args ...any) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, sql, args...)
	return errx.Wrap(err, what, errx.TypeInternal)
}

// open returns no address when it was sealed with another secret: one that
// cannot be read must not stop the others.
func (r *Repository) open(sealed []byte) push.Address {
	var a push.Address
	plain, err := r.box.Open(sealed)
	if err != nil || json.Unmarshal(plain, &a) != nil {
		return push.Address{}
	}
	return a
}

// save takes the address from any other device and runs write with it sealed.
func (r *Repository) save(ctx context.Context, d push.Device, write func(ctx context.Context, sealed []byte) error) error {
	plain, err := json.Marshal(d.Address)
	if err != nil {
		return errx.Wrap(err, "write the address of a device", errx.TypeInternal)
	}
	sealed, err := r.box.Seal(plain)
	if err != nil {
		return errx.Wrap(err, "seal the address of a device", errx.TypeInternal)
	}
	return database.NewRunner(r.pool).Do(ctx, func(ctx context.Context) error {
		if err := r.exec(ctx, "replace device", `DELETE FROM push_devices WHERE endpoint_hash = $1 AND id <> $2`, d.Hash(), d.ID); err != nil {
			return err
		}
		return write(ctx, sealed)
	})
}

// AddDevice implements push.Repository.
func (r *Repository) AddDevice(ctx context.Context, d push.Device) error {
	return r.save(ctx, d, func(ctx context.Context, sealed []byte) error {
		return r.exec(ctx, "insert device", `INSERT INTO push_devices (id, tenant_id, user_id, session_id, name, endpoint_hash, address, created_at, seen_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, d.ID, d.Tenant, d.User, d.Session, d.Name, d.Hash(), sealed, d.CreatedAt, d.SeenAt)
	})
}

// RenewDevice implements push.Repository.
func (r *Repository) RenewDevice(ctx context.Context, d push.Device) (bool, error) {
	there := false
	err := r.save(ctx, d, func(ctx context.Context, sealed []byte) error {
		tag, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE push_devices SET session_id = $3, name = $4, endpoint_hash = $5, address = $6, seen_at = $7
			WHERE id = $1 AND user_id = $2`, d.ID, d.User, d.Session, d.Name, d.Hash(), sealed, d.SeenAt)
		there = tag.RowsAffected() > 0
		return errx.Wrap(err, "renew device", errx.TypeInternal)
	})
	return there, err
}

// DeleteIdle implements push.Finder.
func (r *Repository) DeleteIdle(ctx context.Context, before time.Time) error {
	return r.exec(ctx, "delete idle devices", `DELETE FROM push_devices WHERE seen_at < $1`, before)
}

// DeleteDevice implements push.Repository.
func (r *Repository) DeleteDevice(ctx context.Context, d push.Device) (bool, error) {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `DELETE FROM push_devices WHERE id = $1 AND user_id = $2`, d.ID, d.User)
	return tag.RowsAffected() > 0, errx.Wrap(err, "delete device", errx.TypeInternal)
}

// Devices implements push.Finder.
func (r *Repository) Devices(ctx context.Context, user identity.UserID, since time.Time) ([]push.Device, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT id, tenant_id, user_id, session_id, name, created_at, seen_at, address
		FROM push_devices WHERE user_id = $1 AND seen_at > $2 ORDER BY seen_at DESC, id`, user, since)
	if err != nil {
		return nil, errx.Wrap(err, "list devices", errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (push.Device, error) {
		var d push.Device
		var sealed []byte
		if err := row.Scan(&d.ID, &d.Tenant, &d.User, &d.Session, &d.Name, &d.CreatedAt, &d.SeenAt, &sealed); err != nil {
			return d, err
		}
		d.Address = r.open(sealed)
		return d, nil
	})
	return out, errx.Wrap(err, "list devices", errx.TypeInternal)
}

// Preferences implements push.Repository.
func (r *Repository) Preferences(ctx context.Context, tenant identity.TenantID, user identity.UserID) (push.Preferences, error) {
	var p push.Preferences
	err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT direct, mentions, waiting FROM push_preferences WHERE tenant_id = $1 AND user_id = $2`,
		tenant, user).Scan(&p.Direct, &p.Mentions, &p.Waiting)
	if errors.Is(err, pgx.ErrNoRows) {
		return push.Everything(), nil
	}
	return p, errx.Wrap(err, "find notice preferences", errx.TypeInternal)
}

// SetPreferences implements push.Repository.
func (r *Repository) SetPreferences(ctx context.Context, tenant identity.TenantID, user identity.UserID, p push.Preferences) error {
	return r.exec(ctx, "save notice preferences", `INSERT INTO push_preferences (tenant_id, user_id, direct, mentions, waiting) VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (tenant_id, user_id) DO UPDATE SET direct = $3, mentions = $4, waiting = $5`, tenant, user, p.Direct, p.Mentions, p.Waiting)
}

// AddNotice implements push.Repository. A device removed meanwhile gets none.
func (r *Repository) AddNotice(ctx context.Context, n push.Notice) error {
	return r.exec(ctx, "insert push notice", `INSERT INTO push_notices (id, tenant_id, device_id, user_id, kind, room_id, subject, created_at, due_at, attempts)
		SELECT $1, $2, id, $4, $5, $6, $7, $8, $9, $10 FROM push_devices WHERE id = $3 FOR KEY SHARE
		ON CONFLICT (device_id, subject) DO NOTHING`,
		n.ID, n.Tenant, n.Device, n.User, n.Kind, n.Room, n.Subject, n.CreatedAt, n.DueAt, n.Attempts)
}

// Postpone implements push.Repository.
func (r *Repository) Postpone(ctx context.Context, n push.Notice) error {
	return r.exec(ctx, "postpone push notice", `UPDATE push_notices SET due_at = $3 WHERE tenant_id = $1 AND id = $2`, n.Tenant, n.ID, n.DueAt)
}

// DeleteNotice implements push.Repository.
func (r *Repository) DeleteNotice(ctx context.Context, n push.Notice) error {
	return r.exec(ctx, "delete push notice", `DELETE FROM push_notices WHERE tenant_id = $1 AND id = $2`, n.Tenant, n.ID)
}

// Take implements push.Finder.
func (r *Repository) Take(ctx context.Context, now, until time.Time, limit int) ([]push.Taken, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, `WITH due AS (
			SELECT id, due_at AS since FROM push_notices WHERE due_at <= $1 ORDER BY due_at, id LIMIT $3 FOR UPDATE SKIP LOCKED
		), taken AS (
			UPDATE push_notices n SET due_at = $2, attempts = attempts + 1 FROM due WHERE n.id = due.id RETURNING n.*, due.since
		)
		SELECT n.id, n.tenant_id, n.device_id, n.user_id, n.kind, n.room_id, n.subject, n.created_at, n.due_at, n.attempts,
			d.id, d.tenant_id, d.user_id, d.session_id, d.name, d.created_at, d.seen_at, d.address
		FROM taken n JOIN push_devices d ON d.id = n.device_id ORDER BY n.since, n.id`, now, until, limit)
	if err != nil {
		return nil, errx.Wrap(err, "take push notices", errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (push.Taken, error) {
		var t push.Taken
		var sealed []byte
		n, d := &t.Notice, &t.Device
		if err := row.Scan(&n.ID, &n.Tenant, &n.Device, &n.User, &n.Kind, &n.Room, &n.Subject, &n.CreatedAt, &n.DueAt, &n.Attempts,
			&d.ID, &d.Tenant, &d.User, &d.Session, &d.Name, &d.CreatedAt, &d.SeenAt, &sealed); err != nil {
			return t, err
		}
		d.Address = r.open(sealed)
		return t, nil
	})
	return out, errx.Wrap(err, "take push notices", errx.TypeInternal)
}
