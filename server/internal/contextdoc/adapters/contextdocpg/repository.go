// Package contextdocpg is the Postgres adapter of contextdoc.Repository.
package contextdocpg

import (
	"context"
	"errors"

	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository stores documents in the context_sections, context_versions and
// context_proposals tables.
type Repository struct{ pool *pgxpool.Pool }

var _ contextdoc.Repository = (*Repository)(nil)

// New returns a Repository over pool.
func New(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

// ofDoc takes the tenant, the room and the workspace. The one a document lacks
// is NULL, which equals nothing.
const ofDoc = ` s.tenant_id = $1 AND (s.room_id = $2 OR s.workspace_id = $3)`

func (r *Repository) all(ctx context.Context, what string, doc contextdoc.Doc, body, rest string, args ...any) ([]contextdoc.Version, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT s.section, v.version, `+body+`,
		v.author_tenant_id, v.author_user_id, v.author_workspace_id, v.author_tool, v.reverted_from, v.approved_by, v.created_at
		FROM context_sections s JOIN context_versions v ON v.section_id = s.id WHERE`+ofDoc+rest,
		append([]any{doc.Tenant, doc.Room, doc.Workspace}, args...)...)
	if err != nil {
		return nil, errx.Wrap(err, what, errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (contextdoc.Version, error) {
		var v contextdoc.Version
		err := row.Scan(&v.Section, &v.Number, &v.Body,
			&v.Author.Tenant, &v.Author.User, &v.Author.Workspace, &v.Author.Tool, &v.RevertedFrom, &v.ApprovedBy, &v.CreatedAt)
		return v, err
	})
	return out, errx.Wrap(err, what, errx.TypeInternal)
}

// Lock implements contextdoc.Repository.
func (r *Repository) Lock(ctx context.Context, doc contextdoc.Doc, section contextdoc.Section) (contextdoc.Version, error) {
	gone := errx.NotFound("context not found")
	_, err := database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO context_sections (tenant_id, room_id, workspace_id, section)
		SELECT $1::uuid, $2::uuid, $3::uuid, $4::text
		WHERE EXISTS (SELECT 1 FROM rooms WHERE tenant_id = $1 AND id = $2)
			OR EXISTS (SELECT 1 FROM workspaces WHERE tenant_id = $1 AND id = $3 AND deleted_at IS NULL)
		ON CONFLICT DO NOTHING`, doc.Tenant, doc.Room, doc.Workspace, string(section))
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" { // deleted meanwhile
		return contextdoc.Version{}, gone
	}
	if err != nil {
		return contextdoc.Version{}, errx.Wrap(err, "open context section", errx.TypeInternal)
	}
	var number int64
	err = database.Q(ctx, r.pool).QueryRow(ctx, `SELECT s.version FROM context_sections s WHERE`+ofDoc+` AND s.section = $4 FOR UPDATE`,
		doc.Tenant, doc.Room, doc.Workspace, string(section)).Scan(&number)
	if errors.Is(err, pgx.ErrNoRows) {
		return contextdoc.Version{}, gone
	}
	if err != nil {
		return contextdoc.Version{}, errx.Wrap(err, "lock context section", errx.TypeInternal)
	}
	if number == 0 {
		return contextdoc.Version{Section: section}, nil
	}
	return r.Find(ctx, doc, section, number)
}

// Add implements contextdoc.Repository.
func (r *Repository) Add(ctx context.Context, doc contextdoc.Doc, v contextdoc.Version) error {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `WITH s AS (
			UPDATE context_sections s SET version = $5 WHERE`+ofDoc+` AND s.section = $4 AND s.version = $5 - 1 RETURNING s.id
		)
		INSERT INTO context_versions (section_id, tenant_id, version, body, author_tenant_id, author_user_id, author_workspace_id,
			author_tool, reverted_from, approved_by, created_at)
		SELECT s.id, $1, $5, $6, $7, $8, $9, $10, $11, $12, $13 FROM s`,
		doc.Tenant, doc.Room, doc.Workspace, string(v.Section), v.Number, v.Body,
		v.Author.Tenant, v.Author.User, v.Author.Workspace, v.Author.Tool, v.RevertedFrom, v.ApprovedBy, v.CreatedAt)
	if err != nil {
		return errx.Wrap(err, "insert context version", errx.TypeInternal)
	}
	if tag.RowsAffected() == 0 {
		return errx.Conflict("this version does not follow the current one")
	}
	return nil
}

// Current implements contextdoc.Repository.
func (r *Repository) Current(ctx context.Context, doc contextdoc.Doc) ([]contextdoc.Version, error) {
	return r.all(ctx, "read context", doc, `v.body`, ` AND v.version = s.version ORDER BY s.section`)
}

// Find implements contextdoc.Repository.
func (r *Repository) Find(ctx context.Context, doc contextdoc.Doc, section contextdoc.Section, number int64) (contextdoc.Version, error) {
	found, err := r.all(ctx, "find context version", doc, `v.body`, ` AND s.section = $4 AND v.version = $5`, string(section), number)
	if err != nil {
		return contextdoc.Version{}, err
	}
	if len(found) == 0 {
		return contextdoc.Version{}, errx.NotFound("version not found")
	}
	return found[0], nil
}

// List implements contextdoc.Repository. Versions have no gaps, so the current
// one is also how many there are.
func (r *Repository) List(ctx context.Context, doc contextdoc.Doc, section contextdoc.Section, page query.Pagination) (query.Paginated[contextdoc.Version], error) {
	page = page.Normalize()
	out := query.Paginated[contextdoc.Version]{Page: query.Page{Limit: page.Limit, Offset: page.Offset}}
	err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT coalesce(max(s.version), 0) FROM context_sections s WHERE`+ofDoc+` AND s.section = $4`,
		doc.Tenant, doc.Room, doc.Workspace, string(section)).Scan(&out.Page.Total)
	if err != nil {
		return out, errx.Wrap(err, "count context versions", errx.TypeInternal)
	}
	out.Items, err = r.all(ctx, "list context versions", doc, `''`, ` AND s.section = $4 ORDER BY v.version DESC LIMIT $5 OFFSET $6`,
		string(section), page.Limit, page.Offset)
	return out, err
}

// Delete implements contextdoc.Repository. Versions and proposals go with
// their sections.
func (r *Repository) Delete(ctx context.Context, doc contextdoc.Doc) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `DELETE FROM context_sections s WHERE`+ofDoc, doc.Tenant, doc.Room, doc.Workspace)
	return errx.Wrap(err, "delete context", errx.TypeInternal)
}
