// Package teampg is the Postgres adapter of team.Repository.
package teampg

import (
	"context"
	"errors"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository stores teams in teams and team_members.
type Repository struct{ pool *pgxpool.Pool }

var _ team.Store = (*Repository)(nil)

// New returns a Repository over pool.
func New(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

const columns = `t.tenant_id, t.organization_id, t.slug, t.name, t.created_at`

func scan(row pgx.Row) (team.Team, error) {
	var t team.Team
	err := row.Scan(&t.Tenant, &t.Organization, &t.Slug, &t.Name, &t.CreatedAt)
	return t, err
}

// Create implements team.Repository.
func (r *Repository) Create(ctx context.Context, t team.Team) (bool, error) {
	tag, err := database.Q(ctx, r.pool).Exec(ctx,
		`INSERT INTO teams (tenant_id, organization_id, slug, name, created_at) VALUES ($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`,
		t.Tenant, t.Organization, t.Slug, t.Name, t.CreatedAt)
	return tag.RowsAffected() == 1, errx.Wrap(err, "insert team", errx.TypeInternal)
}

// Update implements team.Repository.
func (r *Repository) Update(ctx context.Context, t team.Team) error {
	tag, err := database.Q(ctx, r.pool).Exec(ctx,
		`UPDATE teams SET organization_id = $2, name = $3 WHERE tenant_id = $1 AND deleted_at IS NULL`, t.Tenant, t.Organization, t.Name)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return errx.Conflict("this organization belongs to another server")
	}
	if err != nil {
		return errx.Wrap(err, "update team", errx.TypeInternal)
	}
	if tag.RowsAffected() == 0 {
		return team.ErrNoTeam()
	}
	return nil
}

// Lock implements team.Repository.
func (r *Repository) Lock(ctx context.Context, tenant identity.TenantID) (team.Team, error) {
	return r.one(ctx, `t.tenant_id = $1 FOR UPDATE`, tenant)
}

// Delete implements team.Repository.
func (r *Repository) Delete(ctx context.Context, tenant identity.TenantID, at time.Time) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE teams SET deleted_at = $2 WHERE tenant_id = $1 AND deleted_at IS NULL`, tenant, at)
	return errx.Wrap(err, "delete team", errx.TypeInternal)
}

func (r *Repository) one(ctx context.Context, where string, arg any) (team.Team, error) {
	t, err := scan(database.Q(ctx, r.pool).QueryRow(ctx, `SELECT `+columns+` FROM teams t WHERE t.deleted_at IS NULL AND `+where, arg))
	if errors.Is(err, pgx.ErrNoRows) {
		return team.Team{}, team.ErrNoTeam()
	}
	return t, errx.Wrap(err, "read team", errx.TypeInternal)
}

// Get implements team.Repository.
func (r *Repository) Get(ctx context.Context, tenant identity.TenantID) (team.Team, error) {
	return r.one(ctx, `t.tenant_id = $1`, tenant)
}

// FindBySlug implements team.Repository.
func (r *Repository) FindBySlug(ctx context.Context, slug string) (team.Team, error) {
	return r.one(ctx, `t.slug = $1`, slug)
}

// FindByOrganization implements team.Repository.
func (r *Repository) FindByOrganization(ctx context.Context, organization identity.OrganizationID) (team.Team, error) {
	return r.one(ctx, `t.organization_id = $1`, organization)
}

// ListByUser implements team.Repository.
func (r *Repository) ListByUser(ctx context.Context, user identity.UserID) ([]team.Team, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT `+columns+` FROM teams t
		JOIN team_members m ON m.tenant_id = t.tenant_id
		WHERE m.user_id = $1 AND m.joined_at IS NOT NULL AND m.left_at IS NULL AND t.deleted_at IS NULL ORDER BY m.joined_at, t.slug`, user)
	if err != nil {
		return nil, errx.Wrap(err, "list teams", errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (team.Team, error) { return scan(row) })
	return out, errx.Wrap(err, "list teams", errx.TypeInternal)
}

// Member implements team.Repository.
func (r *Repository) Member(ctx context.Context, tenant identity.TenantID, user identity.UserID) (team.Member, error) {
	m := team.Member{Tenant: tenant, User: user}
	var joined *time.Time
	err := database.Q(ctx, r.pool).QueryRow(ctx,
		`SELECT joined_at, left_at, role_changed_at, barred, guest FROM team_members WHERE tenant_id = $1 AND user_id = $2`, tenant, user).
		Scan(&joined, &m.LeftAt, &m.RoleChangedAt, &m.Barred, &m.Guest)
	if errors.Is(err, pgx.ErrNoRows) {
		return team.Member{}, errx.NotFound("this person has not been in the server")
	}
	if joined != nil {
		m.JoinedAt = *joined
	}
	return m, errx.Wrap(err, "read team member", errx.TypeInternal)
}

// Guests implements team.Repository.
func (r *Repository) Guests(ctx context.Context, tenant identity.TenantID) ([]identity.UserID, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT user_id FROM team_members
		WHERE tenant_id = $1 AND guest AND joined_at IS NOT NULL AND left_at IS NULL ORDER BY joined_at, user_id`, tenant)
	if err != nil {
		return nil, errx.Wrap(err, "list guests", errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[identity.UserID])
	return out, errx.Wrap(err, "list guests", errx.TypeInternal)
}

// Join implements team.Repository.
func (r *Repository) Join(ctx context.Context, tenant identity.TenantID, user identity.UserID, at time.Time, guest bool) (bool, error) {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO team_members (tenant_id, user_id, joined_at, guest) VALUES ($1,$2,$3,$4)
		ON CONFLICT (tenant_id, user_id) DO UPDATE SET joined_at = excluded.joined_at, left_at = NULL, barred = false, barred_email = '', guest = excluded.guest
		WHERE team_members.joined_at IS NULL OR team_members.left_at < excluded.joined_at`, tenant, user, at, guest)
	return tag.RowsAffected() == 1, errx.Wrap(err, "join team", errx.TypeInternal)
}

// Leave implements team.Repository.
func (r *Repository) Leave(ctx context.Context, tenant identity.TenantID, user identity.UserID, at time.Time) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO team_members (tenant_id, user_id, joined_at, left_at) VALUES ($1,$2,$3,$3)
		ON CONFLICT (tenant_id, user_id) DO UPDATE SET left_at = excluded.left_at, joined_at = coalesce(team_members.joined_at, excluded.joined_at)
		WHERE team_members.left_at IS NULL AND (team_members.joined_at IS NULL OR team_members.joined_at <= excluded.left_at)`, tenant, user, at)
	return errx.Wrap(err, "leave team", errx.TypeInternal)
}

// Bar implements team.Repository.
func (r *Repository) Bar(ctx context.Context, tenant identity.TenantID, user identity.UserID, email string) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE team_members SET barred = true, barred_email = $3
		WHERE tenant_id = $1 AND user_id = $2 AND left_at IS NOT NULL`, tenant, user, email)
	return errx.Wrap(err, "bar from team", errx.TypeInternal)
}

// Barred implements team.Repository.
func (r *Repository) Barred(ctx context.Context, tenant identity.TenantID, email string) (bool, error) {
	if email == "" {
		return false, nil
	}
	var barred bool
	err := database.Q(ctx, r.pool).QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM team_members WHERE tenant_id = $1 AND barred AND barred_email = $2)`, tenant, email).Scan(&barred)
	return barred, errx.Wrap(err, "look for someone taken out", errx.TypeInternal)
}

// MarkRole implements team.Repository.
func (r *Repository) MarkRole(ctx context.Context, tenant identity.TenantID, user identity.UserID, at time.Time, guest bool) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx,
		`INSERT INTO team_members (tenant_id, user_id, role_changed_at, guest) VALUES ($1,$2,$3,$4)
		ON CONFLICT (tenant_id, user_id) DO UPDATE SET role_changed_at = excluded.role_changed_at, guest = excluded.guest`, tenant, user, at, guest)
	return errx.Wrap(err, "mark role change", errx.TypeInternal)
}
