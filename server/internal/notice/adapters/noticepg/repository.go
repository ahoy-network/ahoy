// Package noticepg is the Postgres adapter of notice.Repository.
package noticepg

import (
	"context"
	"errors"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository stores sources in the notice_sources table.
type Repository struct {
	pool *pgxpool.Pool
	box  *secretbox.Box
}

var _ notice.Repository = (*Repository)(nil)

// New returns a Repository over pool.
func New(pool *pgxpool.Pool, box *secretbox.Box) *Repository {
	return &Repository{pool: pool, box: box}
}

const selectSource = `SELECT id, tenant_id, room_id, kind, name, hint, secret_hash, created_by, created_at, last_used_at, seen_at, tools, recipe_known, recipe_own, events, sign_key FROM notice_sources WHERE tenant_id = $1`

func (r *Repository) scan(row pgx.CollectableRow) (notice.Source, error) {
	var s notice.Source
	var sealed []byte
	err := row.Scan(&s.ID, &s.Tenant, &s.Room, &s.Kind, &s.Name, &s.Hint, &s.Hash, &s.CreatedBy, &s.CreatedAt, &s.LastUsedAt, &s.SeenAt, &s.Tools,
		&s.Recipe.Known, &s.Recipe.Own, &s.Events, &sealed)
	// Another AHOY_SESSION_SECRET opens none: someone writes the key again.
	if plain, bad := r.box.Open(sealed); bad == nil {
		s.SignKey = string(plain)
	}
	return s, err
}

func (r *Repository) seal(s notice.Source) ([]byte, error) {
	if s.SignKey == "" {
		return nil, nil
	}
	sealed, err := r.box.Seal([]byte(s.SignKey))
	return sealed, errx.Wrap(err, "seal signing key", errx.TypeInternal)
}

func eventsOf(s notice.Source) []string { return append([]string{}, s.Events...) }

func toolsOf(s notice.Source) notice.Tools { return append(notice.Tools{}, s.Tools...) }

func notFound() error { return errx.NotFound("notices not found") }

func (r *Repository) one(ctx context.Context, sql string, args ...any) (notice.Source, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, sql, args...)
	if err != nil {
		return notice.Source{}, errx.Wrap(err, "find notice source", errx.TypeInternal)
	}
	s, err := pgx.CollectExactlyOneRow(rows, r.scan)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, notFound()
	}
	return s, errx.Wrap(err, "find notice source", errx.TypeInternal)
}

// Create implements notice.Repository.
func (r *Repository) Create(ctx context.Context, s notice.Source) error {
	sealed, err := r.seal(s)
	if err != nil {
		return err
	}
	_, err = database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO notice_sources
		(id, tenant_id, room_id, kind, name, hint, secret_hash, created_by, created_at, last_used_at, seen_at, tools, recipe_known, recipe_own, events, sign_key)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
		s.ID, s.Tenant, s.Room, string(s.Kind), s.Name, s.Hint, s.Hash, s.CreatedBy, s.CreatedAt, s.LastUsedAt, s.SeenAt, toolsOf(s),
		s.Recipe.Known, s.Recipe.Own, eventsOf(s), sealed)
	return errx.Wrap(err, "insert notice source", errx.TypeInternal)
}

// Lock implements notice.Repository.
func (r *Repository) Lock(ctx context.Context, tenant identity.TenantID, in identity.RoomID, id identity.NoticeSourceID) (notice.Source, error) {
	return r.one(ctx, selectSource+` AND room_id = $2 AND id = $3 FOR UPDATE`, tenant, in, id)
}

// Delete implements notice.Repository.
func (r *Repository) Delete(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `DELETE FROM notice_sources WHERE tenant_id = $1 AND id = $2`, tenant, id)
	return errx.Wrap(err, "delete notice source", errx.TypeInternal)
}

// Find implements notice.Repository.
func (r *Repository) Find(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID) (notice.Source, error) {
	return r.one(ctx, selectSource+` AND id = $2`, tenant, id)
}

// FindByHash implements notice.Repository.
func (r *Repository) FindByHash(ctx context.Context, tenant identity.TenantID, hash []byte) (notice.Source, error) {
	return r.one(ctx, selectSource+` AND secret_hash = $2`, tenant, hash)
}

// FindMany implements notice.Repository.
func (r *Repository) FindMany(ctx context.Context, tenant identity.TenantID, ids []identity.NoticeSourceID) ([]notice.Source, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, selectSource+` AND id = ANY($2::uuid[])`, tenant, identity.Strings(ids))
	if err != nil {
		return nil, errx.Wrap(err, "find notice sources", errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, r.scan)
	return out, errx.Wrap(err, "find notice sources", errx.TypeInternal)
}

// SetKey implements notice.Repository.
func (r *Repository) SetKey(ctx context.Context, s notice.Source) error {
	return r.exec(ctx, "set key of notice source", `UPDATE notice_sources SET secret_hash = $3, hint = $4 WHERE tenant_id = $1 AND id = $2`, s.Tenant, s.ID, s.Hash, s.Hint)
}

// Use implements notice.Repository.
func (r *Repository) Use(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID, at time.Time) (int, error) {
	var used int
	err := database.Q(ctx, r.pool).QueryRow(ctx, `UPDATE notice_sources SET last_used_at = $3,
		used = CASE WHEN date_trunc('minute', last_used_at) = date_trunc('minute', $3::timestamptz) THEN used + 1 ELSE 1 END
		WHERE tenant_id = $1 AND id = $2 RETURNING used`, tenant, id, at).Scan(&used)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, notFound()
	}
	return used, errx.Wrap(err, "use notice source", errx.TypeInternal)
}

// List implements notice.Repository.
func (r *Repository) List(ctx context.Context, tenant identity.TenantID, in identity.RoomID, page query.Pagination) (query.Paginated[notice.Source], error) {
	return r.list(ctx, tenant, &in, page)
}

// ListAll implements notice.Repository.
func (r *Repository) ListAll(ctx context.Context, tenant identity.TenantID, page query.Pagination) (query.Paginated[notice.Source], error) {
	return r.list(ctx, tenant, nil, page)
}

func (r *Repository) list(ctx context.Context, tenant identity.TenantID, in *identity.RoomID, page query.Pagination) (query.Paginated[notice.Source], error) {
	page = page.Normalize()
	out := query.Paginated[notice.Source]{Items: []notice.Source{}}
	out.Page.Limit, out.Page.Offset = page.Limit, page.Offset
	const where = ` AND ($2::uuid IS NULL OR room_id = $2)`
	if err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT count(*) FROM notice_sources WHERE tenant_id = $1`+where, tenant, in).Scan(&out.Page.Total); err != nil {
		return out, errx.Wrap(err, "count notice sources", errx.TypeInternal)
	}
	rows, err := database.Q(ctx, r.pool).Query(ctx, selectSource+where+` ORDER BY created_at DESC, id LIMIT $3 OFFSET $4`, tenant, in, page.Limit, page.Offset)
	if err != nil {
		return out, errx.Wrap(err, "list notice sources", errx.TypeInternal)
	}
	out.Items, err = pgx.CollectRows(rows, r.scan)
	return out, errx.Wrap(err, "list notice sources", errx.TypeInternal)
}

// Reserve implements notice.Repository.
func (r *Repository) Reserve(ctx context.Context, t notice.Thread) (notice.Thread, error) {
	q := database.Q(ctx, r.pool)
	if _, err := q.Exec(ctx, `INSERT INTO notice_threads (tenant_id, source_id, name, opener, created_at)
		SELECT tenant_id, id, $3, $4, $5 FROM notice_sources WHERE tenant_id = $1 AND id = $2 AND room_id = $6 FOR KEY SHARE ON CONFLICT DO NOTHING`,
		t.Tenant, t.Source, t.Name, t.Opener, t.CreatedAt, t.Room); err != nil {
		return t, errx.Wrap(err, "reserve thread", errx.TypeInternal)
	}
	err := q.QueryRow(ctx, `SELECT opener, message_id, created_at FROM notice_threads t WHERE tenant_id = $1 AND source_id = $2 AND name = $3
		AND EXISTS (SELECT 1 FROM notice_sources s WHERE s.id = t.source_id AND s.room_id = $4)`,
		t.Tenant, t.Source, t.Name, t.Room).Scan(&t.Opener, &t.Message, &t.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, notFound()
	}
	return t, errx.Wrap(err, "find thread", errx.TypeInternal)
}

func (r *Repository) exec(ctx context.Context, what, sql string, args ...any) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, sql, args...)
	return errx.Wrap(err, what, errx.TypeInternal)
}

// Reopen implements notice.Repository.
func (r *Repository) Reopen(ctx context.Context, t notice.Thread, was string) error {
	return r.exec(ctx, "reopen thread", `UPDATE notice_threads SET opener = $4, created_at = $5
		WHERE tenant_id = $1 AND source_id = $2 AND name = $3 AND opener = $6 AND message_id IS NULL`,
		t.Tenant, t.Source, t.Name, t.Opener, t.CreatedAt, was)
}

// Began implements notice.Repository.
func (r *Repository) Began(ctx context.Context, t notice.Thread) error {
	return r.exec(ctx, "begin thread", `UPDATE notice_threads SET message_id = $5
		WHERE tenant_id = $1 AND source_id = $2 AND name = $3 AND opener = $4 AND message_id IS NULL`,
		t.Tenant, t.Source, t.Name, t.Opener, t.Message)
}

// ForgetThread implements notice.Repository.
func (r *Repository) ForgetThread(ctx context.Context, tenant identity.TenantID, message identity.MessageID) error {
	return r.exec(ctx, "forget thread", `DELETE FROM notice_threads WHERE tenant_id = $1 AND message_id = $2`, tenant, message)
}

// FindThread implements notice.Repository.
func (r *Repository) FindThread(ctx context.Context, tenant identity.TenantID, message identity.MessageID) (notice.Thread, error) {
	t := notice.Thread{Tenant: tenant, Message: message}
	err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT source_id, name, opener, created_at FROM notice_threads WHERE tenant_id = $1 AND message_id = $2`,
		tenant, message).Scan(&t.Source, &t.Name, &t.Opener, &t.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, notFound()
	}
	return t, errx.Wrap(err, "find thread", errx.TypeInternal)
}

// UseThread implements notice.Repository.
func (r *Repository) UseThread(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID, name string, at time.Time) (int, error) {
	var used int
	err := database.Q(ctx, r.pool).QueryRow(ctx, `UPDATE notice_threads SET last_used_at = $4,
		used = CASE WHEN date_trunc('minute', last_used_at) = date_trunc('minute', $4::timestamptz) THEN used + 1 ELSE 1 END
		WHERE tenant_id = $1 AND source_id = $2 AND name = $3 RETURNING used`, tenant, id, name, at).Scan(&used)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return used, errx.Wrap(err, "use thread", errx.TypeInternal)
}

// Update implements notice.Repository.
func (r *Repository) Update(ctx context.Context, s notice.Source) error {
	sealed, err := r.seal(s)
	if err != nil {
		return err
	}
	return r.exec(ctx, "update notice source", `UPDATE notice_sources SET created_by = $3, tools = $4, recipe_known = $5, recipe_own = $6, events = $7, sign_key = $8
		WHERE tenant_id = $1 AND id = $2`, s.Tenant, s.ID, s.CreatedBy, toolsOf(s), s.Recipe.Known, s.Recipe.Own, eventsOf(s), sealed)
}

// Relocate implements notice.Repository.
func (r *Repository) Relocate(ctx context.Context, s notice.Source) error {
	if err := r.exec(ctx, "move notice source", `UPDATE notice_sources SET room_id = $3, created_by = $4 WHERE tenant_id = $1 AND id = $2`, s.Tenant, s.ID, s.Room, s.CreatedBy); err != nil {
		return err
	}
	if err := r.exec(ctx, "forget threads", `DELETE FROM notice_threads WHERE tenant_id = $1 AND source_id = $2`, s.Tenant, s.ID); err != nil {
		return err
	}
	return r.exec(ctx, "unlink agents", `DELETE FROM notice_agents WHERE tenant_id = $1 AND source_id = $2`, s.Tenant, s.ID)
}

// Seen implements notice.Repository.
func (r *Repository) Seen(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID, at time.Time) error {
	return r.exec(ctx, "see notice source", `UPDATE notice_sources SET seen_at = $3 WHERE tenant_id = $1 AND id = $2`, tenant, id, at)
}

// Queue implements notice.Repository.
func (r *Repository) Queue(ctx context.Context, x notice.Outbound) error {
	return r.exec(ctx, "queue message", `INSERT INTO notice_outbox (message_id, tenant_id, source_id, thread, position)
		VALUES ($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, x.Message, x.Tenant, x.Source, x.Thread, x.Position)
}

func (r *Repository) outbound(ctx context.Context, what, sql string, args ...any) ([]notice.Outbound, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, sql, args...)
	if err != nil {
		return nil, errx.Wrap(err, what, errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (notice.Outbound, error) {
		var x notice.Outbound
		err := row.Scan(&x.Tenant, &x.Source, &x.Message, &x.Thread, &x.Position)
		return x, err
	})
	return out, errx.Wrap(err, what, errx.TypeInternal)
}

// Take implements notice.Repository.
func (r *Repository) Take(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID, at, until time.Time, limit int) ([]notice.Outbound, error) {
	return r.outbound(ctx, "take messages", `WITH taken AS (
			UPDATE notice_outbox SET taken_until = $4 WHERE (taken_until IS NULL OR taken_until <= $3) AND message_id IN (
				SELECT message_id FROM (
					SELECT DISTINCT ON (thread) message_id, position, taken_until FROM notice_outbox
					WHERE tenant_id = $1 AND source_id = $2 ORDER BY thread, position) first
				WHERE taken_until IS NULL OR taken_until <= $3 ORDER BY position LIMIT $5)
			RETURNING tenant_id, source_id, message_id, thread, position)
		SELECT * FROM taken ORDER BY position`, tenant, id, at, until, limit)
}

// Waiting implements notice.Repository.
func (r *Repository) Waiting(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID) ([]notice.Outbound, error) {
	return r.outbound(ctx, "list waiting messages", `SELECT tenant_id, source_id, message_id, thread, position FROM notice_outbox
		WHERE tenant_id = $1 AND source_id = $2 ORDER BY position`, tenant, id)
}

// Settle implements notice.Repository.
func (r *Repository) Settle(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID, message identity.MessageID) error {
	return r.exec(ctx, "settle message", `DELETE FROM notice_outbox WHERE tenant_id = $1 AND source_id = $2 AND message_id = $3`, tenant, id, message)
}
