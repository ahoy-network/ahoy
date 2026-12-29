// Package inboxpg is the Postgres adapter of inbox.Repository.
package inboxpg

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/inbox"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository stores items in the inbox_items table.
type Repository struct{ pool *pgxpool.Pool }

var _ inbox.Repository = (*Repository)(nil)

// New returns a Repository over pool.
func New(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

const columns = `id, tenant_id, owner_id, workspace_id, room_id, message_id, reason, state, hold, decided_by, version, created_at, updated_at, delivered_at, thread_id`

func scan(row pgx.CollectableRow) (inbox.Item, error) {
	var i inbox.Item
	err := row.Scan(&i.ID, &i.Tenant, &i.Owner, &i.Workspace, &i.Room, &i.Message, &i.Reason, &i.State, &i.Hold,
		&i.DecidedBy, &i.Version, &i.CreatedAt, &i.UpdatedAt, &i.DeliveredAt, &i.Thread)
	return i, err
}

func (r *Repository) all(ctx context.Context, what, sql string, args ...any) ([]inbox.Item, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, sql, args...)
	if err != nil {
		return nil, errx.Wrap(err, what, errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, scan)
	return out, errx.Wrap(err, what, errx.TypeInternal)
}

// Lock implements inbox.Repository. The lock belongs to no row, because a room
// may have no items yet.
func (r *Repository) Lock(ctx context.Context, tenant identity.TenantID, room identity.RoomID) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`,
		"inbox:"+tenant.String()+":"+room.String())
	return errx.Wrap(err, "lock inbox", errx.TypeInternal)
}

// Add implements inbox.Repository.
func (r *Repository) Add(ctx context.Context, i inbox.Item) (bool, error) {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO inbox_items (`+columns+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
		ON CONFLICT (workspace_id, message_id) DO NOTHING`,
		i.ID, i.Tenant, i.Owner, i.Workspace, i.Room, i.Message, string(i.Reason), string(i.State), string(i.Hold),
		i.DecidedBy, i.Version, i.CreatedAt, i.UpdatedAt, i.DeliveredAt, i.Thread)
	return tag.RowsAffected() == 1, errx.Wrap(err, "insert inbox item", errx.TypeInternal)
}

// Update implements inbox.Repository.
func (r *Repository) Update(ctx context.Context, i inbox.Item) error {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE inbox_items SET state = $4, hold = $5, decided_by = $6, version = $7, updated_at = $8, delivered_at = $9
		WHERE tenant_id = $1 AND owner_id = $2 AND id = $3`,
		i.Tenant, i.Owner, i.ID, string(i.State), string(i.Hold), i.DecidedBy, i.Version, i.UpdatedAt, i.DeliveredAt)
	if err != nil {
		return errx.Wrap(err, "update inbox item", errx.TypeInternal)
	}
	if tag.RowsAffected() == 0 {
		return errx.NotFound("inbox item not found")
	}
	return nil
}

// Find implements inbox.Repository.
func (r *Repository) Find(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.InboxItemID) (inbox.Item, error) {
	found, err := r.all(ctx, "find inbox item",
		`SELECT `+columns+` FROM inbox_items WHERE tenant_id = $1 AND owner_id = $2 AND id = $3`, tenant, owner, id)
	if err != nil {
		return inbox.Item{}, err
	}
	if len(found) == 0 {
		return inbox.Item{}, errx.NotFound("inbox item not found")
	}
	return found[0], nil
}

// OfMessage implements inbox.Repository.
func (r *Repository) OfMessage(ctx context.Context, tenant identity.TenantID, room identity.RoomID, message identity.MessageID) ([]inbox.Item, error) {
	return r.all(ctx, "find items of message",
		`SELECT `+columns+` FROM inbox_items WHERE tenant_id = $1 AND room_id = $2 AND message_id = $3 ORDER BY created_at, id`, tenant, room, message)
}

// List implements inbox.Repository.
func (r *Repository) List(ctx context.Context, tenant identity.TenantID, owner identity.UserID, rooms []identity.RoomID, f inbox.Filter, page query.Pagination) (query.Paginated[inbox.Item], error) {
	page = page.Normalize()
	out := query.Paginated[inbox.Item]{Page: query.Page{Limit: page.Limit, Offset: page.Offset}}
	const from = ` FROM inbox_items WHERE tenant_id = $1 AND owner_id = $2 AND room_id = ANY($3::uuid[])
		AND ($4 = '' OR state = $4) AND ($5::uuid IS NULL OR workspace_id = $5::uuid)
		AND (NOT $6::bool OR id = ANY($7::uuid[]))
		AND (NOT $8::bool OR (state = 'pending' AND hold = '' AND delivered_at IS NULL))
		AND ($9::int = 0 OR EXISTS (SELECT 1 FROM inbox_places p WHERE p.tenant_id = inbox_items.tenant_id AND p.workspace_id = inbox_items.workspace_id
			AND p.room_id = inbox_items.room_id AND p.thread_id IS NOT DISTINCT FROM inbox_items.thread_id AND p.place = $9))`
	args := []any{tenant, owner, identity.Strings(rooms), string(f.State), f.Workspace, f.Items != nil, identity.Strings(f.Items), f.Waking, f.Place}
	if err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT count(*)`+from, args...).Scan(&out.Page.Total); err != nil {
		return out, errx.Wrap(err, "count inbox items", errx.TypeInternal)
	}
	var err error
	out.Items, err = r.all(ctx, "list inbox items", `SELECT `+columns+from+` ORDER BY created_at DESC, id LIMIT $10 OFFSET $11`,
		append(args, page.Limit, page.Offset)...)
	return out, err
}

// DeleteMessage implements inbox.Repository.
func (r *Repository) DeleteMessage(ctx context.Context, tenant identity.TenantID, room identity.RoomID, message identity.MessageID) ([]inbox.Item, error) {
	return r.all(ctx, "delete message from inboxes",
		`DELETE FROM inbox_items WHERE tenant_id = $1 AND room_id = $2 AND message_id = $3 RETURNING `+columns, tenant, room, message)
}

// LockAgent implements inbox.Repository.
func (r *Repository) LockAgent(ctx context.Context, tenant identity.TenantID, workspace identity.WorkspaceID) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`,
		"inbox-places:"+tenant.String()+":"+workspace.String())
	return errx.Wrap(err, "lock conversations of agent", errx.TypeInternal)
}

// Open implements inbox.Repository.
func (r *Repository) Open(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID, rooms []identity.RoomID) ([]inbox.Conversation, error) {
	const what = "list open conversations"
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT i.room_id, i.thread_id, coalesce(max(p.place), 0), min(i.updated_at)
		FROM inbox_items i LEFT JOIN inbox_places p ON p.tenant_id = i.tenant_id AND p.workspace_id = i.workspace_id
			AND p.room_id = i.room_id AND p.thread_id IS NOT DISTINCT FROM i.thread_id
		WHERE i.tenant_id = $1 AND i.owner_id = $2 AND i.workspace_id = $3 AND i.room_id = ANY($4::uuid[]) AND i.state = 'pending' AND i.hold = ''
		GROUP BY i.room_id, i.thread_id ORDER BY min(i.updated_at), i.room_id, i.thread_id`, tenant, owner, workspace, identity.Strings(rooms))
	if err != nil {
		return nil, errx.Wrap(err, what, errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (inbox.Conversation, error) {
		var c inbox.Conversation
		err := row.Scan(&c.Room, &c.Thread, &c.Place, &c.Since)
		return c, err
	})
	return out, errx.Wrap(err, what, errx.TypeInternal)
}

// Take implements inbox.Repository.
func (r *Repository) Take(ctx context.Context, tenant identity.TenantID, workspace identity.WorkspaceID, c inbox.Conversation) error {
	q := database.Q(ctx, r.pool)
	if _, err := q.Exec(ctx, `INSERT INTO inbox_places (tenant_id, workspace_id, room_id, thread_id, place) VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT ON CONSTRAINT inbox_places_key DO UPDATE SET place = EXCLUDED.place`, tenant, workspace, c.Room, c.Thread, c.Place); err != nil {
		return errx.Wrap(err, "take conversation", errx.TypeInternal)
	}
	_, err := q.Exec(ctx, `UPDATE inbox_items SET delivered_at = NULL
		WHERE tenant_id = $1 AND workspace_id = $2 AND room_id = $3 AND thread_id IS NOT DISTINCT FROM $4 AND state = 'pending' AND delivered_at IS NOT NULL`,
		tenant, workspace, c.Room, c.Thread)
	return errx.Wrap(err, "wake for a conversation", errx.TypeInternal)
}

// Reassign implements inbox.Repository.
func (r *Repository) Reassign(ctx context.Context, tenant identity.TenantID, room identity.RoomID, workspace identity.WorkspaceID, owner identity.UserID) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx,
		`UPDATE inbox_items SET owner_id = $4 WHERE tenant_id = $1 AND room_id = $2 AND workspace_id = $3 AND owner_id <> $4`, tenant, room, workspace, owner)
	return errx.Wrap(err, "reassign inbox of agent", errx.TypeInternal)
}

// DeleteAgent implements inbox.Repository.
func (r *Repository) DeleteAgent(ctx context.Context, tenant identity.TenantID, room identity.RoomID, workspace identity.WorkspaceID) ([]inbox.Item, error) {
	if _, err := database.Q(ctx, r.pool).Exec(ctx,
		`DELETE FROM inbox_places WHERE tenant_id = $1 AND room_id = $2 AND workspace_id = $3`, tenant, room, workspace); err != nil {
		return nil, errx.Wrap(err, "forget conversations of agent", errx.TypeInternal)
	}
	return r.all(ctx, "delete inbox of agent",
		`DELETE FROM inbox_items WHERE tenant_id = $1 AND room_id = $2 AND workspace_id = $3 RETURNING `+columns, tenant, room, workspace)
}
