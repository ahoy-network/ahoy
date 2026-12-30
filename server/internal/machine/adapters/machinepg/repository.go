// Package machinepg is the Postgres adapter of machine.Repository.
package machinepg

import (
	"context"
	"errors"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/machine"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository stores machines in the machines table.
type Repository struct{ pool *pgxpool.Pool }

var _ machine.Store = (*Repository)(nil)

// New returns a Repository over pool.
func New(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

const columns = `id, tenant_id, user_id, name, hint, secret_hash, created_at, last_used_at, revoked_at, only_tenant_id`

func scan(row pgx.Row) (machine.Machine, error) {
	var m machine.Machine
	err := row.Scan(&m.ID, &m.Tenant, &m.User, &m.Name, &m.Hint, &m.Hash, &m.CreatedAt, &m.LastUsedAt, &m.RevokedAt, &m.Only)
	return m, err
}

func notFound() error { return errx.NotFound("machine not found") }

// Create implements machine.Repository.
func (r *Repository) Create(ctx context.Context, m machine.Machine) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO machines (`+columns+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		m.ID, m.Tenant, m.User, m.Name, m.Hint, m.Hash, m.CreatedAt, m.LastUsedAt, m.RevokedAt, m.Only)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return errx.Conflict("this secret already exists")
	}
	return errx.Wrap(err, "insert machine", errx.TypeInternal)
}

// Lock implements machine.Repository.
func (r *Repository) Lock(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.MachineID) (machine.Machine, error) {
	m, err := scan(database.Q(ctx, r.pool).QueryRow(ctx,
		`SELECT `+columns+` FROM machines WHERE tenant_id = $1 AND user_id = $2 AND id = $3 FOR UPDATE`, tenant, user, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return machine.Machine{}, notFound()
	}
	return m, errx.Wrap(err, "lock machine", errx.TypeInternal)
}

// Update implements machine.Repository.
func (r *Repository) Update(ctx context.Context, m machine.Machine) error {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE machines SET revoked_at = $4, only_tenant_id = $5 WHERE tenant_id = $1 AND user_id = $2 AND id = $3`,
		m.Tenant, m.User, m.ID, m.RevokedAt, m.Only)
	if err != nil {
		return errx.Wrap(err, "update machine", errx.TypeInternal)
	}
	if tag.RowsAffected() == 0 {
		return notFound()
	}
	return nil
}

// FindByHash implements machine.Repository.
func (r *Repository) FindByHash(ctx context.Context, tenant identity.TenantID, hash []byte) (machine.Machine, error) {
	m, err := scan(database.Q(ctx, r.pool).QueryRow(ctx, `SELECT `+columns+` FROM machines WHERE tenant_id = $1 AND secret_hash = $2`, tenant, hash))
	if errors.Is(err, pgx.ErrNoRows) {
		return machine.Machine{}, notFound()
	}
	return m, errx.Wrap(err, "find machine", errx.TypeInternal)
}

// MarkUsed implements machine.Repository.
func (r *Repository) MarkUsed(ctx context.Context, tenant identity.TenantID, id identity.MachineID, at time.Time) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE machines SET last_used_at = $3
		WHERE tenant_id = $1 AND id = $2 AND (last_used_at IS NULL OR last_used_at < $3)`, tenant, id, at)
	return errx.Wrap(err, "mark machine used", errx.TypeInternal)
}

// FindByUser implements machine.Finder.
func (r *Repository) FindByUser(ctx context.Context, user identity.UserID, id identity.MachineID) (machine.Machine, error) {
	m, err := scan(database.Q(ctx, r.pool).QueryRow(ctx, `SELECT `+columns+` FROM machines WHERE user_id = $1 AND id = $2`, user, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return machine.Machine{}, notFound()
	}
	return m, errx.Wrap(err, "find machine", errx.TypeInternal)
}

// ListByUser implements machine.Finder.
func (r *Repository) ListByUser(ctx context.Context, user identity.UserID, former bool, page query.Pagination) (query.Paginated[machine.Machine], error) {
	page = page.Normalize()
	out := query.Paginated[machine.Machine]{Items: []machine.Machine{}}
	if err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT count(*) FROM machines WHERE user_id = $1 AND ($2 OR revoked_at IS NULL)`, user, former).Scan(&out.Page.Total); err != nil {
		return out, errx.Wrap(err, "count machines", errx.TypeInternal)
	}
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT `+columns+` FROM machines WHERE user_id = $1 AND ($2 OR revoked_at IS NULL)
		ORDER BY created_at DESC, id LIMIT $3 OFFSET $4`, user, former, page.Limit, page.Offset)
	if err != nil {
		return out, errx.Wrap(err, "list machines", errx.TypeInternal)
	}
	defer rows.Close()
	for rows.Next() {
		m, err := scan(rows)
		if err != nil {
			return out, errx.Wrap(err, "scan machine", errx.TypeInternal)
		}
		out.Items = append(out.Items, m)
	}
	if err := rows.Err(); err != nil {
		return out, errx.Wrap(err, "list machines", errx.TypeInternal)
	}
	out.Page.Limit, out.Page.Offset = page.Limit, page.Offset
	return out, nil
}
