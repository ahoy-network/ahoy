package noticepg

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/jackc/pgx/v5"
)

// Link implements notice.Repository.
func (r *Repository) Link(ctx context.Context, x notice.Link) error {
	grants, err := json.Marshal(x.Grants)
	if err != nil {
		return errx.Wrap(err, "write grants", errx.TypeInternal)
	}
	return r.exec(ctx, "link agent", `INSERT INTO notice_agents (source_id, workspace_id, tenant_id, owner_id, grants, created_at)
		SELECT id, $3, tenant_id, $4, $5, $6 FROM notice_sources WHERE tenant_id = $1 AND id = $2
		ON CONFLICT (source_id, workspace_id) DO UPDATE SET owner_id = excluded.owner_id, grants = excluded.grants`,
		x.Tenant, x.Source, x.Workspace, x.Owner, grants, x.CreatedAt)
}

// Unlink implements notice.Repository.
func (r *Repository) Unlink(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID, agent identity.WorkspaceID) error {
	return r.exec(ctx, "unlink agent", `DELETE FROM notice_agents WHERE tenant_id = $1 AND source_id = $2 AND workspace_id = $3`, tenant, id, agent)
}

// UnlinkRoom implements notice.Repository.
func (r *Repository) UnlinkRoom(ctx context.Context, tenant identity.TenantID, in identity.RoomID, agent identity.WorkspaceID) error {
	return r.exec(ctx, "unlink agent", `DELETE FROM notice_agents WHERE tenant_id = $1 AND workspace_id = $3
		AND source_id IN (SELECT id FROM notice_sources WHERE tenant_id = $1 AND room_id = $2)`, tenant, in, agent)
}

// UnlinkOwner implements notice.Repository.
func (r *Repository) UnlinkOwner(ctx context.Context, tenant identity.TenantID, owner identity.UserID, agent identity.WorkspaceID) error {
	return r.exec(ctx, "unlink agent", `DELETE FROM notice_agents WHERE tenant_id = $1 AND owner_id = $2 AND workspace_id = $3`, tenant, owner, agent)
}

func (r *Repository) links(ctx context.Context, where string, args ...any) ([]notice.Link, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT a.tenant_id, a.source_id, a.workspace_id, a.owner_id, a.grants, a.created_at
		FROM notice_agents a JOIN notice_sources s ON s.id = a.source_id WHERE a.tenant_id = $1 AND `+where, args...)
	if err != nil {
		return nil, errx.Wrap(err, "list linked agents", errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (notice.Link, error) {
		var x notice.Link
		err := row.Scan(&x.Tenant, &x.Source, &x.Workspace, &x.Owner, &x.Grants, &x.CreatedAt)
		return x, err
	})
	return out, errx.Wrap(err, "list linked agents", errx.TypeInternal)
}

// Links implements notice.Repository.
func (r *Repository) Links(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID) ([]notice.Link, error) {
	return r.links(ctx, `a.source_id = $2 ORDER BY a.created_at, a.workspace_id`, tenant, id)
}

// LinkedTo implements notice.Repository.
func (r *Repository) LinkedTo(ctx context.Context, tenant identity.TenantID, agent identity.WorkspaceID) ([]notice.Linked, error) {
	links, err := r.links(ctx, `a.workspace_id = $2 ORDER BY s.created_at, s.id`, tenant, agent)
	if err != nil || len(links) == 0 {
		return []notice.Linked{}, err
	}
	ids, of := make([]identity.NoticeSourceID, len(links)), map[identity.NoticeSourceID]notice.Source{}
	for i, x := range links {
		ids[i] = x.Source
	}
	rows, err := database.Q(ctx, r.pool).Query(ctx, selectSource+` AND id = ANY($2::uuid[])`, tenant, identity.Strings(ids))
	if err != nil {
		return nil, errx.Wrap(err, "list linked sources", errx.TypeInternal)
	}
	sources, err := pgx.CollectRows(rows, r.scan)
	if err != nil {
		return nil, errx.Wrap(err, "list linked sources", errx.TypeInternal)
	}
	for _, s := range sources {
		of[s.ID] = s
	}
	out := []notice.Linked{}
	for _, x := range links {
		if s, there := of[x.Source]; there {
			out = append(out, notice.Linked{Source: s, Link: x})
		}
	}
	return out, nil
}

const callColumns = `id, tenant_id, source_id, room_id, message_id, thread, workspace_id, owner_id, client_key, tool, arguments,
	customer_via, customer_id, customer_name, state, result, created_at, updated_at, tell`

func (r *Repository) calls(ctx context.Context, what, sql string, args ...any) ([]notice.Call, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, sql, args...)
	if err != nil {
		return nil, errx.Wrap(err, what, errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (notice.Call, error) {
		var c notice.Call
		var arguments []byte
		err := row.Scan(&c.ID, &c.Tenant, &c.Source, &c.Room, &c.Message, &c.Thread, &c.Workspace, &c.Owner, &c.ClientKey, &c.Tool, &arguments,
			&c.Customer.Via, &c.Customer.ID, &c.Customer.Name, &c.State, &c.Result, &c.CreatedAt, &c.UpdatedAt, &c.Tell)
		c.Arguments = arguments
		return c, err
	})
	return out, errx.Wrap(err, what, errx.TypeInternal)
}

// Ask implements notice.Repository.
func (r *Repository) Ask(ctx context.Context, c notice.Call) (notice.Call, error) {
	if err := r.exec(ctx, "insert call", `INSERT INTO notice_calls (`+callColumns+`)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19) ON CONFLICT (tenant_id, workspace_id, client_key) DO NOTHING`,
		c.ID, c.Tenant, c.Source, c.Room, c.Message, c.Thread, c.Workspace, c.Owner, c.ClientKey, c.Tool, []byte(c.Arguments),
		c.Customer.Via, c.Customer.ID, c.Customer.Name, string(c.State), c.Result, c.CreatedAt, c.UpdatedAt, string(c.Tell)); err != nil {
		return c, err
	}
	return first(r.calls(ctx, "find call", `SELECT `+callColumns+` FROM notice_calls WHERE tenant_id = $1 AND workspace_id = $2 AND client_key = $3`,
		c.Tenant, c.Workspace, c.ClientKey))
}

func first(found []notice.Call, err error) (notice.Call, error) {
	if err != nil {
		return notice.Call{}, err
	}
	if len(found) == 0 {
		return notice.Call{}, notice.ErrNoCall()
	}
	return found[0], nil
}

// FindCall implements notice.Repository.
func (r *Repository) FindCall(ctx context.Context, tenant identity.TenantID, id identity.ConnectorCallID) (notice.Call, error) {
	return first(r.calls(ctx, "find call", `SELECT `+callColumns+` FROM notice_calls WHERE tenant_id = $1 AND id = $2`, tenant, id))
}

// Move implements notice.Repository.
func (r *Repository) Move(ctx context.Context, c notice.Call, from notice.CallState) (bool, error) {
	var id identity.ConnectorCallID
	err := database.Q(ctx, r.pool).QueryRow(ctx, `UPDATE notice_calls SET state = $4, result = $5, updated_at = $6, tell = $7
		WHERE tenant_id = $1 AND id = $2 AND state = $3 RETURNING id`, c.Tenant, c.ID, string(from), string(c.State), c.Result, c.UpdatedAt, string(c.Tell)).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, errx.Wrap(err, "move call", errx.TypeInternal)
}

// TakeCalls implements notice.Repository.
func (r *Repository) TakeCalls(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID, at, since time.Time, limit int) ([]notice.Call, error) {
	return r.calls(ctx, "take calls", `WITH taken AS (
			UPDATE notice_calls SET state = 'taken', updated_at = $3 WHERE state = 'queued' AND id IN (
				SELECT id FROM notice_calls WHERE tenant_id = $1 AND source_id = $2 AND state = 'queued' AND updated_at > $4
				ORDER BY created_at, id LIMIT $5 FOR UPDATE SKIP LOCKED)
			RETURNING `+callColumns+`)
		SELECT * FROM taken ORDER BY created_at, id`, tenant, id, at, since, limit)
}

// CallsAsked implements notice.Repository.
func (r *Repository) CallsAsked(ctx context.Context, tenant identity.TenantID, owner identity.UserID, limit int) ([]notice.Call, error) {
	return r.calls(ctx, "list calls", `SELECT `+callColumns+` FROM notice_calls WHERE tenant_id = $1 AND owner_id = $2 AND state = 'asked'
		ORDER BY created_at DESC, id DESC LIMIT $3`, tenant, owner, limit)
}

// ExpireCalls implements notice.Repository.
func (r *Repository) ExpireCalls(ctx context.Context, tenant identity.TenantID, before, at time.Time) error {
	return r.exec(ctx, "expire calls", `UPDATE notice_calls SET state = 'expired', tell = 'read', updated_at = $3
		WHERE tenant_id = $1 AND state = 'asked' AND created_at <= $2`, tenant, before, at)
}

// CallsToTell implements notice.Repository.
func (r *Repository) CallsToTell(ctx context.Context, tenant identity.TenantID, agent room.Participant, limit int) ([]notice.Call, error) {
	return r.calls(ctx, "list calls to tell", `SELECT `+callColumns+` FROM notice_calls WHERE tenant_id = $1 AND owner_id = $2 AND workspace_id = $3 AND tell <> ''
		ORDER BY created_at DESC, id DESC LIMIT $4`, tenant, agent.User, agent.Workspace, limit)
}

// TellCalls implements notice.Repository.
func (r *Repository) TellCalls(ctx context.Context, tenant identity.TenantID, agent room.Participant, ids []identity.ConnectorCallID, tell notice.Tell) error {
	return r.exec(ctx, "tell calls", `UPDATE notice_calls SET tell = $5 WHERE tenant_id = $1 AND owner_id = $2 AND workspace_id = $3 AND id = ANY($4::uuid[]) AND tell <> ''`,
		tenant, agent.User, agent.Workspace, identity.Strings(ids), string(tell))
}
