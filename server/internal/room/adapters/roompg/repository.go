// Package roompg is the Postgres adapter of room.Repository.
package roompg

import (
	"context"
	"errors"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository stores rooms in the rooms and room_members tables.
type Repository struct{ pool *pgxpool.Pool }

var _ room.Repository = (*Repository)(nil)

// New returns a Repository over pool.
func New(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

const (
	roomColumns = `r.id, r.tenant_id, r.slug, r.name, r.topic, r.visibility, r.join_policy, r.created_at, r.updated_at`

	// me is the viewer's membership: $1 is the tenant and $2 the viewer.
	viewFrom = ` FROM rooms r LEFT JOIN room_members me ON me.room_id = r.id AND me.kind = 'person' AND me.user_id = $2
		WHERE r.tenant_id = $1 AND (r.visibility <> 'private' OR me.id IS NOT NULL)`
	viewSelect = `SELECT ` + roomColumns + `, coalesce(me.role, ''),
		(SELECT count(*) FROM room_members m WHERE m.room_id = r.id AND m.kind = 'person'),
		(SELECT count(*) FROM room_members m WHERE m.room_id = r.id AND m.kind = 'agent')` + viewFrom

	memberSelect = `SELECT m.id, m.tenant_id, m.room_id, m.kind, m.member_tenant_id, m.user_id, m.workspace_id, m.role,
		coalesce(o.role, ''), m.added_by, m.joined_at
		FROM room_members m
		LEFT JOIN room_members o ON m.kind = 'agent' AND o.room_id = m.room_id AND o.kind = 'person' AND o.user_id = m.user_id
		WHERE m.tenant_id = $1`
)

func roomFields(r *room.Room) []any {
	return []any{&r.ID, &r.Tenant, &r.Slug, &r.Name, &r.Topic, &r.Visibility, &r.JoinPolicy, &r.CreatedAt, &r.UpdatedAt}
}

func scanView(row pgx.CollectableRow) (room.View, error) {
	var v room.View
	err := row.Scan(append(roomFields(&v.Room), &v.Role, &v.People, &v.Agents)...)
	return v, err
}

func scanMember(row pgx.CollectableRow) (room.Member, error) {
	var m room.Member
	err := row.Scan(&m.ID, &m.Tenant, &m.Room, &m.Kind, &m.MemberTenant, &m.User, &m.Workspace, &m.Role,
		&m.OwnerRole, &m.AddedBy, &m.JoinedAt)
	return m, err
}

// all runs a query and scans every row.
func all[T any](ctx context.Context, r *Repository, scan pgx.RowToFunc[T], what, sql string, args ...any) ([]T, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, sql, args...)
	if err != nil {
		return nil, errx.Wrap(err, what, errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, scan)
	return out, errx.Wrap(err, what, errx.TypeInternal)
}

// one is all for a query that must find a row.
func one[T any](ctx context.Context, r *Repository, scan pgx.RowToFunc[T], noun, sql string, args ...any) (T, error) {
	found, err := all(ctx, r, scan, "find "+noun, sql, args...)
	if err != nil || len(found) == 0 {
		var zero T
		if err == nil {
			err = errx.NotFound(noun + " not found")
		}
		return zero, err
	}
	return found[0], nil
}

func violates(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == constraint
}

func slugError(err error, slug, what string) error {
	if violates(err, "rooms_slug_key") {
		return errx.Conflict("there is already a room #"+slug).WithDetail("field", "slug")
	}
	return errx.Wrap(err, what, errx.TypeInternal)
}

// Create implements room.Repository.
func (r *Repository) Create(ctx context.Context, x room.Room) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO rooms
		(id, tenant_id, slug, name, topic, visibility, join_policy, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		x.ID, x.Tenant, x.Slug, x.Name, x.Topic, string(x.Visibility), string(x.JoinPolicy), x.CreatedAt, x.UpdatedAt)
	return slugError(err, x.Slug, "insert room")
}

// Update implements room.Repository.
func (r *Repository) Update(ctx context.Context, x room.Room) error {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE rooms
		SET slug = $3, name = $4, topic = $5, visibility = $6, join_policy = $7, updated_at = $8 WHERE tenant_id = $1 AND id = $2`,
		x.Tenant, x.ID, x.Slug, x.Name, x.Topic, string(x.Visibility), string(x.JoinPolicy), x.UpdatedAt)
	if err != nil {
		return slugError(err, x.Slug, "update room")
	}
	return found(tag, "room")
}

// Delete implements room.Repository.
func (r *Repository) Delete(ctx context.Context, tenant identity.TenantID, id identity.RoomID) error {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `DELETE FROM rooms WHERE tenant_id = $1 AND id = $2`, tenant, id)
	if err != nil {
		return errx.Wrap(err, "delete room", errx.TypeInternal)
	}
	return found(tag, "room")
}

func found(tag pgconn.CommandTag, noun string) error {
	if tag.RowsAffected() == 0 {
		return errx.NotFound(noun + " not found")
	}
	return nil
}

// Lock implements room.Repository.
func (r *Repository) Lock(ctx context.Context, tenant identity.TenantID, id identity.RoomID) (room.Room, error) {
	return one(ctx, r, func(row pgx.CollectableRow) (room.Room, error) {
		var x room.Room
		err := row.Scan(roomFields(&x)...)
		return x, err
	}, "room", `SELECT `+roomColumns+` FROM rooms r WHERE r.tenant_id = $1 AND r.id = $2 FOR UPDATE`, tenant, id)
}

// View implements room.Repository.
func (r *Repository) View(ctx context.Context, tenant identity.TenantID, viewer identity.UserID, id identity.RoomID) (room.View, error) {
	return one(ctx, r, scanView, "room", viewSelect+` AND r.id = $3`, tenant, viewer, id)
}

// List implements room.Repository.
func (r *Repository) List(ctx context.Context, tenant identity.TenantID, viewer identity.UserID, filter room.Filter, page query.Pagination) (query.Paginated[room.View], error) {
	const joined = ` AND ($3::boolean IS NULL OR (me.id IS NOT NULL) = $3::boolean)`
	page = page.Normalize()
	out := query.Paginated[room.View]{Page: query.Page{Limit: page.Limit, Offset: page.Offset}}
	if err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT count(*)`+viewFrom+joined, tenant, viewer, filter.Joined).Scan(&out.Page.Total); err != nil {
		return out, errx.Wrap(err, "count rooms", errx.TypeInternal)
	}
	var err error
	out.Items, err = all(ctx, r, scanView, "list rooms", viewSelect+joined+` ORDER BY r.slug COLLATE "C" LIMIT $4 OFFSET $5`,
		tenant, viewer, filter.Joined, page.Limit, page.Offset)
	return out, err
}

// AddMember implements room.Repository.
func (r *Repository) AddMember(ctx context.Context, m room.Member) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO room_members
		(id, tenant_id, room_id, kind, member_tenant_id, user_id, workspace_id, role, added_by, joined_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		m.ID, m.Tenant, m.Room, string(m.Kind), m.MemberTenant, m.User, m.Workspace, string(m.Role), m.AddedBy, m.JoinedAt)
	if violates(err, "room_members_person_key") || violates(err, "room_members_agent_key") {
		return errx.Conflict("already in the room")
	}
	return ownerError(err, "insert member")
}

func ownerError(err error, what string) error {
	if violates(err, "room_members_owner_key") {
		return errx.Conflict("the room already has an owner")
	}
	return errx.Wrap(err, what, errx.TypeInternal)
}

// FindMember implements room.Repository.
func (r *Repository) FindMember(ctx context.Context, tenant identity.TenantID, id identity.RoomID, member identity.MemberID) (room.Member, error) {
	return one(ctx, r, scanMember, "member", memberSelect+` AND m.room_id = $2 AND m.id = $3`, tenant, id, member)
}

// FindPerson implements room.Repository.
func (r *Repository) FindPerson(ctx context.Context, tenant identity.TenantID, id identity.RoomID, user identity.UserID) (room.Member, error) {
	return one(ctx, r, scanMember, "member", memberSelect+` AND m.room_id = $2 AND m.kind = 'person' AND m.user_id = $3`, tenant, id, user)
}

const memberOrder = ` ORDER BY m.kind DESC, array_position(ARRAY['owner', 'admin', 'member', 'observer'], m.role), m.joined_at, m.id`

// AgentsOf implements room.Repository.
func (r *Repository) AgentsOf(ctx context.Context, tenant identity.TenantID, id identity.RoomID, owner identity.UserID) ([]room.Member, error) {
	return all(ctx, r, scanMember, "find agents", memberSelect+` AND m.room_id = $2 AND m.kind = 'agent' AND m.user_id = $3`+memberOrder,
		tenant, id, owner)
}

// Members implements room.Repository.
func (r *Repository) Members(ctx context.Context, tenant identity.TenantID, id identity.RoomID, page query.Pagination) (query.Paginated[room.Member], error) {
	page = page.Normalize()
	out := query.Paginated[room.Member]{Page: query.Page{Limit: page.Limit, Offset: page.Offset}}
	if err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT count(*) FROM room_members WHERE tenant_id = $1 AND room_id = $2`,
		tenant, id).Scan(&out.Page.Total); err != nil {
		return out, errx.Wrap(err, "count members", errx.TypeInternal)
	}
	var err error
	out.Items, err = all(ctx, r, scanMember, "list members", memberSelect+` AND m.room_id = $2`+memberOrder+` LIMIT $3 OFFSET $4`,
		tenant, id, page.Limit, page.Offset)
	return out, err
}

// UpdateRole implements room.Repository.
func (r *Repository) UpdateRole(ctx context.Context, tenant identity.TenantID, id identity.MemberID, role room.Role) error {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE room_members SET role = $3 WHERE tenant_id = $1 AND id = $2`, tenant, id, string(role))
	if err != nil {
		return ownerError(err, "update role")
	}
	return found(tag, "member")
}

// RemoveMember implements room.Repository.
func (r *Repository) RemoveMember(ctx context.Context, tenant identity.TenantID, id identity.MemberID) error {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `DELETE FROM room_members WHERE tenant_id = $1 AND id = $2`, tenant, id)
	if err != nil {
		return errx.Wrap(err, "delete member", errx.TypeInternal)
	}
	return found(tag, "member")
}
