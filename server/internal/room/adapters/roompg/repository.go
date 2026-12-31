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
	roomColumns = `r.id, r.tenant_id, r.kind, coalesce(r.dm_key, ''), r.slug, r.name, r.topic, r.visibility, r.join_policy,
		r.wake_mode, r.agents_paused, r.context_requires_approval, r.is_default, r.created_at, r.updated_at`

	// me is the viewer's membership: $1 is the tenant and $2 the viewer.
	viewFrom = ` FROM rooms r LEFT JOIN room_members me ON me.room_id = r.id AND me.kind = 'person' AND me.user_id = $2
		WHERE r.tenant_id = $1 AND (r.visibility <> 'private' OR me.id IS NOT NULL)`
	viewSelect = `SELECT ` + roomColumns + `, coalesce(me.role, ''),
		(SELECT count(*) FROM room_members m WHERE m.room_id = r.id AND m.kind = 'person'),
		(SELECT count(*) FROM room_members m WHERE m.room_id = r.id AND m.kind = 'agent')` + viewFrom

	memberSelect = `SELECT m.id, m.tenant_id, m.room_id, m.kind, m.member_tenant_id, m.user_id, m.workspace_id, m.role,
		coalesce(o.role, ''), m.hears, m.trusted, m.added_by, m.joined_at
		FROM room_members m
		LEFT JOIN room_members o ON m.kind = 'agent' AND o.room_id = m.room_id AND o.kind = 'person' AND o.user_id = m.user_id
		WHERE m.tenant_id = $1`
)

func roomFields(r *room.Room) []any {
	return []any{
		&r.ID, &r.Tenant, &r.Kind, &r.DMKey, &r.Slug, &r.Name, &r.Topic, &r.Visibility, &r.JoinPolicy,
		&r.WakeMode, &r.AgentsPaused, &r.ContextRequiresApproval, &r.Default, &r.CreatedAt, &r.UpdatedAt,
	}
}

func scanRoom(row pgx.CollectableRow) (room.Room, error) {
	var r room.Room
	err := row.Scan(roomFields(&r)...)
	return r, err
}

func scanView(row pgx.CollectableRow) (room.View, error) {
	var v room.View
	err := row.Scan(append(roomFields(&v.Room), &v.Role, &v.People, &v.Agents)...)
	return v, err
}

func scanMember(row pgx.CollectableRow) (room.Member, error) {
	var m room.Member
	err := row.Scan(&m.ID, &m.Tenant, &m.Room, &m.Kind, &m.MemberTenant, &m.User, &m.Workspace, &m.Role,
		&m.OwnerRole, &m.Hears, &m.Trusted, &m.AddedBy, &m.JoinedAt)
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
		return errx.Conflict("there is already a channel #"+slug).WithDetail("field", "slug")
	}
	return errx.Wrap(err, what, errx.TypeInternal)
}

// Create implements room.Repository.
func (r *Repository) Create(ctx context.Context, x room.Room) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO rooms
		(id, tenant_id, kind, dm_key, slug, name, topic, visibility, join_policy, wake_mode, agents_paused, context_requires_approval,
			is_default, created_at, updated_at)
		VALUES ($1,$2,$3,nullif($4, ''),$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`,
		x.ID, x.Tenant, string(x.Kind), x.DMKey, x.Slug, x.Name, x.Topic, string(x.Visibility), string(x.JoinPolicy),
		string(x.WakeMode), x.AgentsPaused, x.ContextRequiresApproval, x.Default, x.CreatedAt, x.UpdatedAt)
	if violates(err, "rooms_dm_key") {
		return errx.Conflict("the direct message already exists")
	}
	return slugError(err, x.Slug, "insert room")
}

// Update implements room.Repository.
func (r *Repository) Update(ctx context.Context, x room.Room) error {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE rooms
		SET slug = $3, name = $4, topic = $5, visibility = $6, join_policy = $7, wake_mode = $8, agents_paused = $9, updated_at = $10,
			context_requires_approval = $11, is_default = $12
		WHERE tenant_id = $1 AND id = $2`,
		x.Tenant, x.ID, x.Slug, x.Name, x.Topic, string(x.Visibility), string(x.JoinPolicy), string(x.WakeMode), x.AgentsPaused, x.UpdatedAt,
		x.ContextRequiresApproval, x.Default)
	if err != nil {
		return slugError(err, x.Slug, "update room")
	}
	return found(tag, "room")
}

// SetDMKey implements room.Repository.
func (r *Repository) SetDMKey(ctx context.Context, tenant identity.TenantID, id identity.RoomID, key string) error {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE rooms SET dm_key = $3 WHERE tenant_id = $1 AND id = $2 AND kind = 'dm'`, tenant, id, key)
	if violates(err, "rooms_dm_key") {
		return errx.Conflict("the direct message already exists")
	}
	if err != nil {
		return errx.Wrap(err, "change key of direct message", errx.TypeInternal)
	}
	return found(tag, "direct message")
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

const findRoom = `SELECT ` + roomColumns + ` FROM rooms r WHERE r.tenant_id = $1 AND `

// Lock implements room.Repository.
func (r *Repository) Lock(ctx context.Context, tenant identity.TenantID, id identity.RoomID) (room.Room, error) {
	return one(ctx, r, scanRoom, "room", findRoom+`r.id = $2 FOR UPDATE`, tenant, id)
}

// Find implements room.Repository.
func (r *Repository) Find(ctx context.Context, tenant identity.TenantID, id identity.RoomID) (room.Room, error) {
	return one(ctx, r, scanRoom, "room", findRoom+`r.id = $2`, tenant, id)
}

// FindMany implements room.Repository.
func (r *Repository) FindMany(ctx context.Context, tenant identity.TenantID, ids []identity.RoomID) ([]room.Room, error) {
	return all(ctx, r, scanRoom, "find rooms", findRoom+`r.id = ANY($2::uuid[])`, tenant, identity.Strings(ids))
}

// FindDM implements room.Repository.
func (r *Repository) FindDM(ctx context.Context, tenant identity.TenantID, key string) (room.Room, error) {
	return one(ctx, r, scanRoom, "direct message", findRoom+`r.dm_key = $2`, tenant, key)
}

// View implements room.Repository.
func (r *Repository) View(ctx context.Context, tenant identity.TenantID, viewer identity.UserID, id identity.RoomID) (room.View, error) {
	return one(ctx, r, scanView, "room", viewSelect+` AND r.id = $3`, tenant, viewer, id)
}

// List implements room.Repository.
func (r *Repository) List(ctx context.Context, tenant identity.TenantID, viewer identity.UserID, filter room.Filter, page query.Pagination) (query.Paginated[room.View], error) {
	const matching = ` AND ($3::boolean IS NULL OR (me.id IS NOT NULL) = $3::boolean) AND r.kind = $4`
	page = page.Normalize()
	out := query.Paginated[room.View]{Page: query.Page{Limit: page.Limit, Offset: page.Offset}}
	if err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT count(*)`+viewFrom+matching,
		tenant, viewer, filter.Joined, string(filter.Kind)).Scan(&out.Page.Total); err != nil {
		return out, errx.Wrap(err, "count rooms", errx.TypeInternal)
	}
	var err error
	out.Items, err = all(ctx, r, scanView, "list rooms",
		viewSelect+matching+` ORDER BY r.slug COLLATE "C", r.created_at DESC, r.id LIMIT $5 OFFSET $6`,
		tenant, viewer, filter.Joined, string(filter.Kind), page.Limit, page.Offset)
	return out, err
}

// AddMember implements room.Repository.
func (r *Repository) AddMember(ctx context.Context, m room.Member) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO room_members
		(id, tenant_id, room_id, kind, member_tenant_id, user_id, workspace_id, role, added_by, joined_at, hears, trusted)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		m.ID, m.Tenant, m.Room, string(m.Kind), m.MemberTenant, m.User, m.Workspace, string(m.Role), m.AddedBy, m.JoinedAt, string(m.Hears), m.Trusted)
	if violates(err, "room_members_person_key") || violates(err, "room_members_agent_key") {
		return errx.Conflict("already in the conversation")
	}
	return ownerError(err, "insert member")
}

func ownerError(err error, what string) error {
	if violates(err, "room_members_owner_key") {
		return errx.Conflict("the channel already has an owner")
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

// FindAgent implements room.Repository.
func (r *Repository) FindAgent(ctx context.Context, tenant identity.TenantID, id identity.RoomID, workspace identity.WorkspaceID) (room.Member, error) {
	return one(ctx, r, scanMember, "member", memberSelect+` AND m.room_id = $2 AND m.workspace_id = $3`, tenant, id, workspace)
}

// Shared implements room.Repository.
func (r *Repository) Shared(ctx context.Context, tenant identity.TenantID, user identity.UserID, workspace identity.WorkspaceID) (room.Member, error) {
	return one(ctx, r, scanMember, "member", memberSelect+` AND m.workspace_id = $3 AND EXISTS (
		SELECT 1 FROM room_members me WHERE me.room_id = m.room_id AND me.kind = 'person' AND me.user_id = $2) LIMIT 1`,
		tenant, user, workspace)
}

// Companions implements room.Repository.
func (r *Repository) Companions(ctx context.Context, tenant identity.TenantID, user identity.UserID) ([]room.Participant, error) {
	return all(ctx, r, func(row pgx.CollectableRow) (room.Participant, error) {
		var p room.Participant
		var workspace *identity.WorkspaceID
		err := row.Scan(&p.User, &workspace)
		if workspace != nil {
			p.Workspace = *workspace
		}
		return p, err
	}, "find companions", `SELECT DISTINCT m.user_id, m.workspace_id FROM room_members me
		JOIN room_members m ON m.tenant_id = me.tenant_id AND m.room_id = me.room_id
		WHERE me.tenant_id = $1 AND me.kind = 'person' AND me.user_id = $2 AND (m.kind = 'agent' OR m.user_id <> $2)`, tenant, user)
}

// InRooms implements room.Repository.
func (r *Repository) InRooms(ctx context.Context, tenant identity.TenantID, user identity.UserID) (bool, error) {
	var some bool
	err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM room_members m JOIN rooms r ON r.id = m.room_id
		WHERE m.tenant_id = $1 AND m.kind = 'person' AND m.user_id = $2 AND r.kind = 'room')`, tenant, user).Scan(&some)
	return some, errx.Wrap(err, "look for the rooms of someone", errx.TypeInternal)
}

// MembershipsOf implements room.Repository.
func (r *Repository) MembershipsOf(ctx context.Context, tenant identity.TenantID, user identity.UserID) ([]room.Member, error) {
	return all(ctx, r, scanMember, "find memberships", memberSelect+` AND m.kind = 'person' AND m.user_id = $2`, tenant, user)
}

// MembershipsOfAgent implements room.Repository.
func (r *Repository) MembershipsOfAgent(ctx context.Context, tenant identity.TenantID, workspace identity.WorkspaceID) ([]room.Member, error) {
	return all(ctx, r, scanMember, "find agent memberships", memberSelect+` AND m.kind = 'agent' AND m.workspace_id = $2`, tenant, workspace)
}

// PeopleIn implements room.Repository.
func (r *Repository) PeopleIn(ctx context.Context, tenant identity.TenantID, id identity.RoomID, users []identity.UserID) ([]identity.UserID, error) {
	return all(ctx, r, pgx.RowTo[identity.UserID], "find people", `SELECT user_id FROM room_members
		WHERE tenant_id = $1 AND room_id = $2 AND kind = 'person' AND user_id = ANY($3::uuid[])`, tenant, id, identity.Strings(users))
}

const memberOrder = ` ORDER BY m.kind DESC, array_position(ARRAY['owner', 'admin', 'member', 'observer'], m.role), m.joined_at, m.id`

// MembersOf implements room.Repository.
func (r *Repository) MembersOf(ctx context.Context, tenant identity.TenantID, rooms []identity.RoomID) ([]room.Member, error) {
	return all(ctx, r, scanMember, "find members", memberSelect+` AND m.room_id = ANY($2::uuid[])`+memberOrder, tenant, identity.Strings(rooms))
}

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

// UpdateHears implements room.Repository.
func (r *Repository) UpdateHears(ctx context.Context, tenant identity.TenantID, id identity.MemberID, hears room.Hears) error {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE room_members SET hears = $3 WHERE tenant_id = $1 AND id = $2`, tenant, id, string(hears))
	if err != nil {
		return errx.Wrap(err, "update what reaches a member", errx.TypeInternal)
	}
	return found(tag, "member")
}

// UpdateTrusted implements room.Repository.
func (r *Repository) UpdateTrusted(ctx context.Context, tenant identity.TenantID, id identity.MemberID, trusted bool) error {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE room_members SET trusted = $3 WHERE tenant_id = $1 AND id = $2`, tenant, id, trusted)
	if err != nil {
		return errx.Wrap(err, "update what a member writes by itself", errx.TypeInternal)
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

// Defaults implements room.Repository.
func (r *Repository) Defaults(ctx context.Context, tenant identity.TenantID) ([]room.Room, error) {
	return all(ctx, r, scanRoom, "find default rooms", findRoom+`r.is_default ORDER BY r.slug`, tenant)
}

// Empty implements room.Repository.
func (r *Repository) Empty(ctx context.Context, tenant identity.TenantID) (bool, error) {
	var some bool
	err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rooms WHERE tenant_id = $1 AND kind = 'room')`, tenant).Scan(&some)
	return !some, errx.Wrap(err, "look for rooms", errx.TypeInternal)
}
