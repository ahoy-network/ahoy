// Package personpg is the Postgres adapter of person.Repository.
package personpg

import (
	"context"
	"errors"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository stores people in the people table.
type Repository struct{ pool *pgxpool.Pool }

var _ person.Repository = (*Repository)(nil)

// New returns a Repository over pool.
func New(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

const columns = `tenant_id, user_id, organization_id, handle, name, email, created_at, last_seen_at,
	name_chosen, title, status, location, timezone, about, away, here_at, hides_presence`

func scan(row pgx.Row) (person.Person, error) {
	var p person.Person
	var here *time.Time
	err := row.Scan(&p.Tenant, &p.User, &p.Organization, &p.Handle, &p.Name, &p.Email, &p.CreatedAt, &p.LastSeenAt,
		&p.NameChosen, &p.Title, &p.Status, &p.Location, &p.Timezone, &p.About, &p.Away, &here, &p.HidesPresence)
	if here != nil {
		p.HereAt = *here
	}
	return p, err
}

// moment is t, or NULL when it is not known.
func moment(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// Create implements person.Repository. ON CONFLICT rather than catching the
// error: a failed statement would abort the caller's transaction.
func (r *Repository) Create(ctx context.Context, p person.Person) (bool, error) {
	if free, err := database.ClaimHandle(ctx, r.pool, p.Tenant, p.Handle); err != nil || !free {
		return false, err
	}
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO people (`+columns+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17) ON CONFLICT DO NOTHING`,
		p.Tenant, p.User, p.Organization, p.Handle, p.Name, p.Email, p.CreatedAt, p.LastSeenAt,
		p.NameChosen, p.Title, p.Status, p.Location, p.Timezone, p.About, p.Away, moment(p.HereAt), p.HidesPresence)
	if err != nil {
		return false, errx.Wrap(err, "insert person", errx.TypeInternal)
	}
	if tag.RowsAffected() == 0 { // this same person is there, with another handle
		return false, database.ReleaseHandle(ctx, r.pool, p.Tenant, p.Handle)
	}
	return true, nil
}

// Find implements person.Repository.
func (r *Repository) Find(ctx context.Context, tenant identity.TenantID, user identity.UserID) (person.Person, error) {
	return r.one(ctx, `user_id = $2`, tenant, user)
}

// Lock implements person.Repository.
func (r *Repository) Lock(ctx context.Context, tenant identity.TenantID, user identity.UserID) (person.Person, error) {
	return r.one(ctx, `user_id = $2 FOR UPDATE`, tenant, user)
}

// FindByHandle implements person.Repository.
func (r *Repository) FindByHandle(ctx context.Context, tenant identity.TenantID, handle string) (person.Person, error) {
	return r.one(ctx, `handle = $2 AND NOT away`, tenant, handle)
}

// one returns the person of the tenant that where, about $2, picks.
func (r *Repository) one(ctx context.Context, where string, tenant identity.TenantID, value any) (person.Person, error) {
	p, err := scan(database.Q(ctx, r.pool).QueryRow(ctx, `SELECT `+columns+` FROM people WHERE tenant_id = $1 AND `+where, tenant, value))
	if errors.Is(err, pgx.ErrNoRows) {
		return person.Person{}, errx.NotFound("person not found")
	}
	if err != nil {
		return person.Person{}, errx.Wrap(err, "find person", errx.TypeInternal)
	}
	return p, nil
}

// FindMany implements person.Repository.
func (r *Repository) FindMany(ctx context.Context, tenant identity.TenantID, users []identity.UserID) ([]person.Person, error) {
	out := []person.Person{}
	if len(users) == 0 {
		return out, nil
	}
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT `+columns+` FROM people WHERE tenant_id = $1 AND user_id = ANY($2::uuid[])`,
		tenant, identity.Strings(users))
	if err != nil {
		return nil, errx.Wrap(err, "find people", errx.TypeInternal)
	}
	defer rows.Close()
	for rows.Next() {
		p, err := scan(rows)
		if err != nil {
			return nil, errx.Wrap(err, "scan person", errx.TypeInternal)
		}
		out = append(out, p)
	}
	return out, errx.Wrap(rows.Err(), "find people", errx.TypeInternal)
}

// List implements person.Repository.
func (r *Repository) List(ctx context.Context, tenant identity.TenantID, circle identity.Circle, page query.Pagination) (query.Paginated[person.Person], error) {
	const found = ` FROM people WHERE tenant_id = $1 AND NOT away AND ($2 OR user_id = ANY($3::uuid[]))`
	page = page.Normalize()
	out := query.Paginated[person.Person]{Items: []person.Person{}, Page: query.Page{Limit: page.Limit, Offset: page.Offset}}
	if err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT count(*)`+found, tenant, circle.Everyone, identity.Strings(circle.People)).Scan(&out.Page.Total); err != nil {
		return out, errx.Wrap(err, "count people", errx.TypeInternal)
	}
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT `+columns+found+` ORDER BY handle COLLATE "C" LIMIT $4 OFFSET $5`,
		tenant, circle.Everyone, identity.Strings(circle.People), page.Limit, page.Offset)
	if err != nil {
		return out, errx.Wrap(err, "list people", errx.TypeInternal)
	}
	defer rows.Close()
	for rows.Next() {
		p, err := scan(rows)
		if err != nil {
			return out, errx.Wrap(err, "scan person", errx.TypeInternal)
		}
		out.Items = append(out.Items, p)
	}
	return out, errx.Wrap(rows.Err(), "list people", errx.TypeInternal)
}

// Refresh implements person.Repository.
func (r *Repository) Refresh(ctx context.Context, p person.Person) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE people
		SET organization_id = $3, name = CASE WHEN name_chosen THEN name ELSE $4 END, email = $5, last_seen_at = $6
		WHERE tenant_id = $1 AND user_id = $2 AND last_seen_at <= $6`,
		p.Tenant, p.User, p.Organization, p.Name, p.Email, p.LastSeenAt)
	return errx.Wrap(err, "update person", errx.TypeInternal)
}

// UpdateProfile implements person.Repository.
func (r *Repository) UpdateProfile(ctx context.Context, p person.Person) error {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE people
		SET name = $3, name_chosen = $4, title = $5, status = $6, location = $7, timezone = $8, about = $9
		WHERE tenant_id = $1 AND user_id = $2`,
		p.Tenant, p.User, p.Name, p.NameChosen, p.Title, p.Status, p.Location, p.Timezone, p.About)
	if err != nil {
		return errx.Wrap(err, "update profile", errx.TypeInternal)
	}
	if tag.RowsAffected() == 0 {
		return errx.NotFound("person not found")
	}
	return nil
}

// UpdatePresence implements person.Repository.
func (r *Repository) UpdatePresence(ctx context.Context, p person.Person) error {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE people SET here_at = $3, hides_presence = $4 WHERE tenant_id = $1 AND user_id = $2`,
		p.Tenant, p.User, moment(p.HereAt), p.HidesPresence)
	if err != nil {
		return errx.Wrap(err, "update presence", errx.TypeInternal)
	}
	if tag.RowsAffected() == 0 {
		return errx.NotFound("person not found")
	}
	return nil
}

// UpdateHandle implements person.Repository.
func (r *Repository) UpdateHandle(ctx context.Context, tenant identity.TenantID, user identity.UserID, handle string) error {
	p, err := r.Find(ctx, tenant, user)
	if err != nil || p.Handle == handle {
		return err
	}
	free, err := database.ClaimHandle(ctx, r.pool, tenant, handle)
	if err != nil {
		return err
	}
	if !free {
		return errx.Conflict("handle "+handle+" is taken").WithDetail("field", "handle")
	}
	if err := database.ReleaseHandle(ctx, r.pool, tenant, p.Handle); err != nil {
		return err
	}
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE people SET handle = $3 WHERE tenant_id = $1 AND user_id = $2`, tenant, user, handle)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return errx.Conflict("handle "+handle+" is taken").WithDetail("field", "handle")
	}
	if err != nil {
		return errx.Wrap(err, "update handle", errx.TypeInternal)
	}
	if tag.RowsAffected() == 0 {
		return errx.NotFound("person not found")
	}
	return nil
}

// SetAway implements person.Repository.
func (r *Repository) SetAway(ctx context.Context, tenant identity.TenantID, user identity.UserID, away bool) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE people SET away = $3 WHERE tenant_id = $1 AND user_id = $2`, tenant, user, away)
	return errx.Wrap(err, "mark person", errx.TypeInternal)
}
