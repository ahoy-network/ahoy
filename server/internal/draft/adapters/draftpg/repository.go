// Package draftpg is the Postgres adapter of draft.Repository.
package draftpg

import (
	"context"
	"encoding/json"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/draft"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository stores drafts in the drafts table.
type Repository struct{ pool *pgxpool.Pool }

var _ draft.Repository = (*Repository)(nil)

// New returns a Repository over pool.
func New(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

const columns = `id, tenant_id, owner_id, workspace_id, room_id, message_id, thread_root_id, origin, state, body, tool, client_key, sent_id, created_at, updated_at, delivered_at, files, to_outside, edited, reason, tell`

func scan(row pgx.CollectableRow) (draft.Draft, error) {
	var d draft.Draft
	var key *string
	var files []byte
	err := row.Scan(&d.ID, &d.Tenant, &d.Owner, &d.Workspace, &d.Room, &d.Message, &d.Thread, &d.Origin, &d.State, &d.Body, &d.Tool,
		&key, &d.Sent, &d.CreatedAt, &d.UpdatedAt, &d.DeliveredAt, &files, &d.ToOutside, &d.Edited, &d.Reason, &d.Tell)
	if err != nil {
		return d, err
	}
	if key != nil {
		d.ClientKey = *key
	}
	if err := json.Unmarshal(files, &d.Files); err != nil {
		return d, err
	}
	if len(d.Files) == 0 {
		d.Files = nil
	}
	return d, nil
}

// stored is what the column keeps of the files, which is never null.
func stored(files []file.Info) []file.Info {
	if files == nil {
		return []file.Info{}
	}
	return files
}

func (r *Repository) all(ctx context.Context, what, sql string, args ...any) ([]draft.Draft, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, sql, args...)
	if err != nil {
		return nil, errx.Wrap(err, what, errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, scan)
	return out, errx.Wrap(err, what, errx.TypeInternal)
}

// Lock implements draft.Repository. The lock belongs to no row, because a
// person may have no drafts yet.
func (r *Repository) Lock(ctx context.Context, tenant identity.TenantID, owner identity.UserID) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`,
		"drafts:"+tenant.String()+":"+owner.String())
	return errx.Wrap(err, "lock drafts", errx.TypeInternal)
}

// Add implements draft.Repository.
func (r *Repository) Add(ctx context.Context, d draft.Draft) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO drafts (`+columns+`)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,nullif($12,''),$13,$14,$15,$16,$17,$18,$19,$20,$21)`,
		d.ID, d.Tenant, d.Owner, d.Workspace, d.Room, d.Message, d.Thread, string(d.Origin), string(d.State), d.Body, d.Tool,
		d.ClientKey, d.Sent, d.CreatedAt, d.UpdatedAt, d.DeliveredAt, stored(d.Files), d.ToOutside, d.Edited, d.Reason, string(d.Tell))
	return errx.Wrap(err, "insert draft", errx.TypeInternal)
}

// Update implements draft.Repository.
func (r *Repository) Update(ctx context.Context, d draft.Draft) error {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE drafts SET state = $4, body = $5, tool = $6, sent_id = $7, updated_at = $8, delivered_at = $9, files = $10, to_outside = $11,
		edited = $12, reason = $13, tell = $14
		WHERE tenant_id = $1 AND owner_id = $2 AND id = $3`,
		d.Tenant, d.Owner, d.ID, string(d.State), d.Body, d.Tool, d.Sent, d.UpdatedAt, d.DeliveredAt, stored(d.Files), d.ToOutside, d.Edited, d.Reason, string(d.Tell))
	if err != nil {
		return errx.Wrap(err, "update draft", errx.TypeInternal)
	}
	if tag.RowsAffected() == 0 {
		return errx.NotFound("draft not found")
	}
	return nil
}

// Find implements draft.Repository.
func (r *Repository) Find(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.DraftID) (draft.Draft, error) {
	found, err := r.all(ctx, "find draft", `SELECT `+columns+` FROM drafts WHERE tenant_id = $1 AND owner_id = $2 AND id = $3`, tenant, owner, id)
	if err != nil {
		return draft.Draft{}, err
	}
	if len(found) == 0 {
		return draft.Draft{}, errx.NotFound("draft not found")
	}
	return found[0], nil
}

// List implements draft.Repository.
func (r *Repository) List(ctx context.Context, tenant identity.TenantID, f draft.Filter, page query.Pagination) (query.Paginated[draft.Draft], error) {
	page = page.Normalize()
	out := query.Paginated[draft.Draft]{Page: query.Page{Limit: page.Limit, Offset: page.Offset}}
	states := make([]string, len(f.States))
	for i, s := range f.States {
		states[i] = string(s)
	}
	const from = ` FROM drafts WHERE tenant_id = $1
		AND ($2::uuid IS NULL OR owner_id = $2::uuid) AND ($3::uuid IS NULL OR workspace_id = $3::uuid)
		AND ($4::uuid IS NULL OR message_id = $4::uuid)
		AND (NOT $5::bool OR room_id = ANY($6::uuid[])) AND (NOT $7::bool OR id = ANY($8::uuid[]))
		AND (cardinality($9::text[]) = 0 OR state = ANY($9::text[]))
		AND ($10 = '' OR origin = $10) AND ($11 = '' OR client_key = $11) AND (NOT $12::bool OR delivered_at IS NULL)
		AND (NOT $13::bool OR tell <> '')`
	args := []any{tenant, f.Owner, f.Workspace, f.Message, f.Rooms != nil, identity.Strings(f.Rooms), f.Drafts != nil, identity.Strings(f.Drafts),
		states, string(f.Origin), f.Key, f.Unheard, f.Untold}
	if err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT count(*)`+from, args...).Scan(&out.Page.Total); err != nil {
		return out, errx.Wrap(err, "count drafts", errx.TypeInternal)
	}
	var err error
	out.Items, err = r.all(ctx, "list drafts", `SELECT `+columns+from+` ORDER BY created_at DESC, id LIMIT $14 OFFSET $15`, append(args, page.Limit, page.Offset)...)
	return out, err
}
