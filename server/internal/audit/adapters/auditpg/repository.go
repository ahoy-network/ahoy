// Package auditpg is the Postgres adapter of audit.Repository. A trigger on
// the table rejects updates and deletes.
package auditpg

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/audit"
	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository stores entries in the audit_events table.
type Repository struct{ pool *pgxpool.Pool }

var _ audit.Repository = (*Repository)(nil)

// New returns a Repository over pool.
func New(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

const columns = `id, tenant_id, actor_tenant_id, actor_user_id, actor_workspace_id, action, subject_kind, subject_id, summary, occurred_at`

// Append implements audit.Repository.
func (r *Repository) Append(ctx context.Context, e audit.Entry) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO audit_events (`+columns+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) ON CONFLICT (id) DO NOTHING`,
		e.ID, e.Tenant, e.ActorTenant, e.ActorUser, e.ActorWorkspace, e.Action, e.SubjectKind, e.SubjectID, e.Summary, e.OccurredAt)
	return errx.Wrap(err, "append audit entry", errx.TypeInternal)
}

// List implements audit.Repository.
func (r *Repository) List(ctx context.Context, tenant identity.TenantID, f audit.Filter, page query.Pagination) (query.Paginated[audit.Entry], error) {
	page = page.Normalize()
	out := query.Paginated[audit.Entry]{Items: []audit.Entry{}, Page: query.Page{Limit: page.Limit, Offset: page.Offset}}
	const where = ` FROM audit_events WHERE tenant_id = $1 AND ($2 = '' OR subject_kind = $2) AND ($3 = '' OR subject_id = $3)`
	if err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT count(*)`+where, tenant, f.SubjectKind, f.SubjectID).Scan(&out.Page.Total); err != nil {
		return out, errx.Wrap(err, "count audit entries", errx.TypeInternal)
	}
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT `+columns+where+` ORDER BY occurred_at DESC, id LIMIT $4 OFFSET $5`,
		tenant, f.SubjectKind, f.SubjectID, page.Limit, page.Offset)
	if err != nil {
		return out, errx.Wrap(err, "list audit entries", errx.TypeInternal)
	}
	defer rows.Close()
	for rows.Next() {
		var e audit.Entry
		if err := rows.Scan(&e.ID, &e.Tenant, &e.ActorTenant, &e.ActorUser, &e.ActorWorkspace, &e.Action,
			&e.SubjectKind, &e.SubjectID, &e.Summary, &e.OccurredAt); err != nil {
			return out, errx.Wrap(err, "scan audit entry", errx.TypeInternal)
		}
		out.Items = append(out.Items, e)
	}
	return out, errx.Wrap(rows.Err(), "list audit entries", errx.TypeInternal)
}
