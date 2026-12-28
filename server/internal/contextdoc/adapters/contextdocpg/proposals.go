package contextdocpg

import (
	"context"
	"errors"

	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const proposalColumns = `p.id, s.section, p.base_version, p.body,
	p.author_tenant_id, p.author_user_id, p.author_workspace_id, p.author_tool, p.state, p.version, p.decided_by, p.created_at, p.decided_at`

func scanProposal(row pgx.CollectableRow, p *contextdoc.Proposal, before ...any) error {
	return row.Scan(append(before, &p.ID, &p.Section, &p.Base, &p.Body,
		&p.Author.Tenant, &p.Author.User, &p.Author.Workspace, &p.Author.Tool, &p.State, &p.Version, &p.DecidedBy, &p.CreatedAt, &p.DecidedAt)...)
}

func (r *Repository) proposals(ctx context.Context, what string, doc contextdoc.Doc, rest string, args ...any) ([]contextdoc.Proposal, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT `+proposalColumns+`
		FROM context_sections s JOIN context_proposals p ON p.section_id = s.id WHERE`+ofDoc+rest,
		append([]any{doc.Tenant, doc.Room, doc.Workspace}, args...)...)
	if err != nil {
		return nil, errx.Wrap(err, what, errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (contextdoc.Proposal, error) {
		var p contextdoc.Proposal
		err := scanProposal(row, &p)
		return p, err
	})
	return out, errx.Wrap(err, what, errx.TypeInternal)
}

// AddProposal implements contextdoc.Repository.
func (r *Repository) AddProposal(ctx context.Context, doc contextdoc.Doc, p contextdoc.Proposal) error {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO context_proposals (id, section_id, tenant_id, base_version, body,
			author_tenant_id, author_user_id, author_workspace_id, author_tool, state, version, decided_by, created_at, decided_at)
		SELECT $5, s.id, $1, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16 FROM context_sections s WHERE`+ofDoc+` AND s.section = $4`,
		doc.Tenant, doc.Room, doc.Workspace, string(p.Section), p.ID, p.Base, p.Body,
		p.Author.Tenant, p.Author.User, p.Author.Workspace, p.Author.Tool, string(p.State), p.Version, p.DecidedBy, p.CreatedAt, p.DecidedAt)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.ConstraintName == "context_proposals_pending_key" {
		return errx.Conflict("this agent already has a proposal waiting in this section")
	}
	if err != nil {
		return errx.Wrap(err, "insert context proposal", errx.TypeInternal)
	}
	if tag.RowsAffected() == 0 {
		return errx.NotFound("context not found")
	}
	return nil
}

// UpdateProposal implements contextdoc.Repository.
func (r *Repository) UpdateProposal(ctx context.Context, doc contextdoc.Doc, p contextdoc.Proposal) error {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE context_proposals p SET state = $5, version = $6, decided_by = $7, decided_at = $8
		FROM context_sections s WHERE s.id = p.section_id AND p.id = $4 AND`+ofDoc,
		doc.Tenant, doc.Room, doc.Workspace, p.ID, string(p.State), p.Version, p.DecidedBy, p.DecidedAt)
	if err != nil {
		return errx.Wrap(err, "update context proposal", errx.TypeInternal)
	}
	if tag.RowsAffected() == 0 {
		return errx.NotFound("proposal not found")
	}
	return nil
}

// FindProposal implements contextdoc.Repository.
func (r *Repository) FindProposal(ctx context.Context, doc contextdoc.Doc, id identity.ContextProposalID) (contextdoc.Proposal, error) {
	found, err := r.proposals(ctx, "find context proposal", doc, ` AND p.id = $4`, id)
	if err != nil {
		return contextdoc.Proposal{}, err
	}
	if len(found) == 0 {
		return contextdoc.Proposal{}, errx.NotFound("proposal not found")
	}
	return found[0], nil
}

// Proposals implements contextdoc.Repository.
func (r *Repository) Proposals(ctx context.Context, doc contextdoc.Doc, filter contextdoc.ProposalFilter, page query.Pagination) (query.Paginated[contextdoc.Proposal], error) {
	const which = ` AND p.state = 'pending' AND ($4 = '' OR s.section = $4) AND ($5::uuid IS NULL OR p.author_workspace_id = $5)`
	page = page.Normalize()
	out := query.Paginated[contextdoc.Proposal]{Page: query.Page{Limit: page.Limit, Offset: page.Offset}}
	err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT count(*) FROM context_sections s JOIN context_proposals p ON p.section_id = s.id WHERE`+ofDoc+which,
		doc.Tenant, doc.Room, doc.Workspace, string(filter.Section), filter.Workspace).Scan(&out.Page.Total)
	if err != nil {
		return out, errx.Wrap(err, "count context proposals", errx.TypeInternal)
	}
	out.Items, err = r.proposals(ctx, "list context proposals", doc, which+` ORDER BY p.created_at, p.id LIMIT $6 OFFSET $7`,
		string(filter.Section), filter.Workspace, page.Limit, page.Offset)
	return out, err
}

// PendingIn implements contextdoc.Repository.
func (r *Repository) PendingIn(ctx context.Context, tenant identity.TenantID, rooms []identity.RoomID, page query.Pagination) (query.Paginated[contextdoc.Placed], error) {
	const which = ` FROM context_sections s JOIN context_proposals p ON p.section_id = s.id
		WHERE s.tenant_id = $1 AND s.room_id = ANY($2::uuid[]) AND p.state = 'pending'`
	page = page.Normalize()
	out := query.Paginated[contextdoc.Placed]{Page: query.Page{Limit: page.Limit, Offset: page.Offset}}
	q, ids := database.Q(ctx, r.pool), identity.Strings(rooms)
	if err := q.QueryRow(ctx, `SELECT count(*)`+which, tenant, ids).Scan(&out.Page.Total); err != nil {
		return out, errx.Wrap(err, "count pending context proposals", errx.TypeInternal)
	}
	rows, err := q.Query(ctx, `SELECT s.room_id, `+proposalColumns+which+` ORDER BY p.created_at, p.id LIMIT $3 OFFSET $4`,
		tenant, ids, page.Limit, page.Offset)
	if err != nil {
		return out, errx.Wrap(err, "list pending context proposals", errx.TypeInternal)
	}
	out.Items, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (contextdoc.Placed, error) {
		var x contextdoc.Placed
		err := scanProposal(row, &x.Proposal, &x.Room)
		return x, err
	})
	return out, errx.Wrap(err, "list pending context proposals", errx.TypeInternal)
}

// PendingBy implements contextdoc.Repository.
func (r *Repository) PendingBy(ctx context.Context, tenant identity.TenantID, workspace identity.WorkspaceID) ([]contextdoc.Placed, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT s.room_id, `+proposalColumns+`
		FROM context_sections s JOIN context_proposals p ON p.section_id = s.id
		WHERE s.tenant_id = $1 AND s.room_id IS NOT NULL AND p.author_workspace_id = $2 AND p.state = 'pending'
		ORDER BY p.created_at, p.id`, tenant, workspace)
	if err != nil {
		return nil, errx.Wrap(err, "list an agent's pending context proposals", errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (contextdoc.Placed, error) {
		var x contextdoc.Placed
		err := scanProposal(row, &x.Proposal, &x.Room)
		return x, err
	})
	return out, errx.Wrap(err, "list an agent's pending context proposals", errx.TypeInternal)
}
