// Package bottoolpg is the Postgres adapter of bottool.Repository. The access of
// a bot is sealed (secretbox) before it reaches the table.
package bottoolpg

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository implements bottool.Repository.
type Repository struct {
	pool *pgxpool.Pool
	box  *secretbox.Box
}

var _ bottool.Repository = (*Repository)(nil)

// New returns a Repository over pool.
func New(pool *pgxpool.Pool, box *secretbox.Box) *Repository {
	return &Repository{pool: pool, box: box}
}

// Lock implements bottool.Repository.
func (r *Repository) Lock(ctx context.Context, tenant identity.TenantID) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "bottools:"+tenant.String())
	return errx.Wrap(err, "lock bot tools", errx.TypeInternal)
}

// Tools implements bottool.Repository.
func (r *Repository) Tools(ctx context.Context, tenant identity.TenantID) ([]bottool.Tool, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT id, name, title, about, address, headers, asks, reviewed, sign_in, sign_in_at, app, added_by, added_at
		FROM bot_tools WHERE tenant_id = $1 ORDER BY title COLLATE "C", id`, tenant)
	if err != nil {
		return nil, errx.Wrap(err, "list bot tools", errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (bottool.Tool, error) {
		t := bottool.Tool{Tenant: tenant}
		var app []byte
		err := row.Scan(&t.ID, &t.Name, &t.Title, &t.About, &t.Address, &t.Headers, &t.Asks, &t.Reviewed, &t.SignIn, &t.SignInAt, &app, &t.AddedBy, &t.AddedAt)
		t.AddedAt = t.AddedAt.UTC()
		// Another AHOY_SESSION_SECRET opens none: an administrator writes it again.
		if plain, bad := r.box.Open(app); err == nil && bad == nil {
			err = json.Unmarshal(plain, &t.App)
		}
		return t, err
	})
	return out, errx.Wrap(err, "list bot tools", errx.TypeInternal)
}

// Create implements bottool.Repository.
func (r *Repository) Create(ctx context.Context, t bottool.Tool) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO bot_tools (id, tenant_id, name, title, about, address, headers, asks, reviewed, sign_in, sign_in_at, added_by, added_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		t.ID, t.Tenant, t.Name, t.Title, t.About, t.Address, t.Headers, t.Asks, t.Reviewed, t.SignIn, t.SignInAt, t.AddedBy, t.AddedAt)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return errx.Conflict("this server already has " + t.Name)
	}
	return errx.Wrap(err, "insert bot tool", errx.TypeInternal)
}

// one runs a statement that has to find its row.
func (r *Repository) one(ctx context.Context, what, sql string, args ...any) error {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, sql, args...)
	if err == nil && tag.RowsAffected() == 0 {
		return bottool.NotFound()
	}
	return errx.Wrap(err, what, errx.TypeInternal)
}

// UpdateApp implements bottool.Repository.
func (r *Repository) UpdateApp(ctx context.Context, tenant identity.TenantID, id identity.BotToolID, app bottool.App) error {
	sealed, err := r.seal(app)
	if err != nil {
		return err
	}
	return r.one(ctx, "save app of tool", `UPDATE bot_tools SET app = $3 WHERE tenant_id = $1 AND id = $2`, tenant, id, sealed)
}

func (r *Repository) seal(what any) ([]byte, error) {
	plain, err := json.Marshal(what)
	if err != nil {
		return nil, errx.Wrap(err, "encode access of bot", errx.TypeInternal)
	}
	sealed, err := r.box.Seal(plain)
	return sealed, errx.Wrap(err, "seal access of bot", errx.TypeInternal)
}

// held is what is sealed of a connection.
type held struct {
	Values map[string]string `json:"values"`
	Grant  *bottool.Grant    `json:"grant,omitempty"`
}

// Delete implements bottool.Repository.
func (r *Repository) Delete(ctx context.Context, tenant identity.TenantID, id identity.BotToolID) error {
	return r.one(ctx, "delete bot tool", `DELETE FROM bot_tools WHERE tenant_id = $1 AND id = $2`, tenant, id)
}

// Connections implements bottool.Repository.
func (r *Repository) Connections(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID) ([]bottool.Connection, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT tool_id, sealed, key_by, state, tools, updated_at, mode, exceptions, actions
		FROM bot_tool_connections WHERE tenant_id = $1 AND workspace_id = $2 ORDER BY created_at, tool_id`, tenant, bot)
	if err != nil {
		return nil, errx.Wrap(err, "list connections of bot", errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (bottool.Connection, error) {
		c := bottool.Connection{Tenant: tenant, Bot: bot, Values: map[string]string{}}
		var sealed []byte
		var by *identity.UserID
		if err := row.Scan(&c.Tool, &sealed, &by, &c.State, &c.Count, &c.UpdatedAt, &c.Rules.Mode, &c.Rules.Exceptions, &c.Actions); err != nil {
			return c, err
		}
		c.UpdatedAt = c.UpdatedAt.UTC()
		if by != nil {
			c.KeyBy = *by
		}
		// Another AHOY_SESSION_SECRET opens none: the person writes them again.
		if plain, err := r.box.Open(sealed); err == nil {
			h := held{Values: c.Values}
			err = json.Unmarshal(plain, &h)
			c.Values, c.Grant = h.Values, h.Grant
			return c, err
		}
		return c, nil
	})
	return out, errx.Wrap(err, "list connections of bot", errx.TypeInternal)
}

// Bots implements bottool.Repository.
func (r *Repository) Bots(ctx context.Context, tenant identity.TenantID) (map[identity.BotToolID][]identity.WorkspaceID, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT tool_id, workspace_id FROM bot_tool_connections WHERE tenant_id = $1 ORDER BY created_at`, tenant)
	if err != nil {
		return nil, errx.Wrap(err, "list bots with tools", errx.TypeInternal)
	}
	out := map[identity.BotToolID][]identity.WorkspaceID{}
	var tool identity.BotToolID
	var bot identity.WorkspaceID
	_, err = pgx.ForEachRow(rows, []any{&tool, &bot}, func() error {
		out[tool] = append(out[tool], bot)
		return nil
	})
	return out, errx.Wrap(err, "list bots with tools", errx.TypeInternal)
}

// Update implements bottool.Repository.
func (r *Repository) Update(ctx context.Context, c bottool.Connection) error {
	sealed, err := r.seal(held{Values: c.Values, Grant: c.Grant})
	if err != nil {
		return err
	}
	var by *identity.UserID
	if !c.KeyBy.IsZero() {
		by = &c.KeyBy
	}
	exceptions, actions := c.Rules.Exceptions, c.Actions
	if exceptions == nil {
		exceptions = map[string]bottool.Permit{}
	}
	if actions == nil {
		actions = []bottool.Action{}
	}
	_, err = database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO bot_tool_connections AS had (tenant_id, workspace_id, tool_id, sealed, key_by, state, tools, updated_at, mode, exceptions, actions)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		ON CONFLICT (workspace_id, tool_id) DO UPDATE SET sealed = EXCLUDED.sealed, key_by = EXCLUDED.key_by, state = EXCLUDED.state,
			tools = EXCLUDED.tools, updated_at = EXCLUDED.updated_at,
			mode = EXCLUDED.mode, exceptions = EXCLUDED.exceptions, actions = EXCLUDED.actions
		WHERE had.tenant_id = EXCLUDED.tenant_id`,
		c.Tenant, c.Bot, c.Tool, sealed, by, c.State, c.Count, c.UpdatedAt, c.Rules.Mode, exceptions, actions)
	return errx.Wrap(err, "save connection of bot", errx.TypeInternal)
}

// Remove implements bottool.Repository.
func (r *Repository) Remove(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID, id identity.BotToolID) error {
	return r.one(ctx, "delete connection of bot", `DELETE FROM bot_tool_connections WHERE tenant_id = $1 AND workspace_id = $2 AND tool_id = $3`, tenant, bot, id)
}
