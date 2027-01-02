// Package botpackpg is the Postgres adapter of botpack.Repository. The secrets
// of a bot are sealed (secretbox) before they reach the table.
package botpackpg

import (
	"context"
	"errors"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository implements botpack.Repository.
type Repository struct {
	pool *pgxpool.Pool
	box  *secretbox.Box
}

var _ botpack.Store = (*Repository)(nil)

// New returns a Repository over pool.
func New(pool *pgxpool.Pool, box *secretbox.Box) *Repository {
	return &Repository{pool: pool, box: box}
}

func (r *Repository) exec(ctx context.Context, what, sql string, args ...any) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, sql, args...)
	return errx.Wrap(err, what, errx.TypeInternal)
}

// Create implements botpack.Repository.
func (r *Repository) Create(ctx context.Context, p botpack.Package) error {
	return r.exec(ctx, "insert bot package", `INSERT INTO bot_packages (id, tenant_id, uploaded_by, size, received, created_at) VALUES ($1,$2,$3,$4,$5,$6)`,
		p.ID, p.Tenant, p.By, p.Size, p.Received, p.CreatedAt)
}

// Lock implements botpack.Repository.
func (r *Repository) Lock(ctx context.Context, tenant identity.TenantID, id identity.BotPackageID) (botpack.Package, error) {
	p := botpack.Package{ID: id, Tenant: tenant}
	err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT uploaded_by, size, received, manifest, workspace_id, created_at FROM bot_packages
		WHERE tenant_id = $1 AND id = $2 FOR UPDATE`, tenant, id).
		Scan(&p.By, &p.Size, &p.Received, &p.Manifest, &p.Program, &p.CreatedAt)
	p.CreatedAt = p.CreatedAt.UTC()
	return p, found(err, "lock bot package")
}

func found(err error, what string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return botpack.NotFound()
	}
	return errx.Wrap(err, what, errx.TypeInternal)
}

// AddPart implements botpack.Repository.
func (r *Repository) AddPart(ctx context.Context, tenant identity.TenantID, id identity.BotPackageID, part botpack.Part) error {
	return r.exec(ctx, "insert part of bot package", `INSERT INTO bot_package_parts (tenant_id, package_id, start, data) VALUES ($1,$2,$3,$4)`,
		tenant, id, part.Offset, part.Data)
}

// Update implements botpack.Repository.
func (r *Repository) Update(ctx context.Context, p botpack.Package) error {
	return r.exec(ctx, "update bot package", `UPDATE bot_packages SET received = $3, manifest = $4, workspace_id = $5 WHERE tenant_id = $1 AND id = $2`,
		p.Tenant, p.ID, p.Received, p.Manifest, p.Program)
}

// Content implements botpack.Repository.
func (r *Repository) Content(ctx context.Context, tenant identity.TenantID, id identity.BotPackageID) ([]byte, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT data FROM bot_package_parts WHERE tenant_id = $1 AND package_id = $2 ORDER BY start`, tenant, id)
	if err != nil {
		return nil, errx.Wrap(err, "read bot package", errx.TypeInternal)
	}
	out := []byte{}
	var part []byte
	_, err = pgx.ForEachRow(rows, []any{&part}, func() error {
		out = append(out, part...)
		return nil
	})
	return out, errx.Wrap(err, "read bot package", errx.TypeInternal)
}

// Delete implements botpack.Repository.
func (r *Repository) Delete(ctx context.Context, tenant identity.TenantID, id identity.BotPackageID) error {
	return r.exec(ctx, "delete bot package", `DELETE FROM bot_packages WHERE tenant_id = $1 AND id = $2`, tenant, id)
}

// DropUnused implements botpack.Repository.
func (r *Repository) DropUnused(ctx context.Context, tenant identity.TenantID, by identity.UserID) error {
	return r.exec(ctx, "delete unused bot packages", `DELETE FROM bot_packages WHERE tenant_id = $1 AND uploaded_by = $2 AND workspace_id IS NULL`, tenant, by)
}

// Setup implements botpack.Repository.
func (r *Repository) Setup(ctx context.Context, tenant identity.TenantID, workspace identity.ProgramID) (botpack.Setup, error) {
	s := botpack.Setup{Tenant: tenant, Program: workspace, Secrets: map[string]botpack.Secret{}}
	err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT s.package_id, p.manifest, s.chosen, s.conversations, s.environments, s.while_working, s.turn_minutes, s.bot_can_ask, s.published, s.revision, s.updated_at
		FROM bot_setups s JOIN bot_packages p ON p.id = s.package_id WHERE s.tenant_id = $1 AND s.workspace_id = $2`, tenant, workspace).
		Scan(&s.Package, &s.Manifest, &s.Values, &s.Conversations, &s.Environments, &s.WhileWorking, &s.TurnMinutes, &s.BotCanAsk, &s.Published, &s.Revision, &s.UpdatedAt)
	if err != nil {
		return s, found(err, "find bot setup")
	}
	s.UpdatedAt = s.UpdatedAt.UTC()
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT setting, sealed, written_by FROM bot_secrets WHERE tenant_id = $1 AND workspace_id = $2`, tenant, workspace)
	if err != nil {
		return s, errx.Wrap(err, "find bot secrets", errx.TypeInternal)
	}
	var setting string
	var sealed []byte
	var by identity.UserID
	_, err = pgx.ForEachRow(rows, []any{&setting, &sealed, &by}, func() error {
		// Another AHOY_SESSION_SECRET opens none: the person writes them again.
		if plain, err := r.box.Open(sealed); err == nil {
			s.Secrets[setting] = botpack.Secret{Value: string(plain), By: by}
		}
		return nil
	})
	return s, errx.Wrap(err, "find bot secrets", errx.TypeInternal)
}

// LockSetup implements botpack.Repository.
func (r *Repository) LockSetup(ctx context.Context, tenant identity.TenantID, workspace identity.ProgramID) (botpack.Setup, error) {
	if err := r.exec(ctx, "lock bot setup", `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "botsetup:"+workspace.String()); err != nil {
		return botpack.Setup{}, err
	}
	return r.Setup(ctx, tenant, workspace)
}

// SaveSetup implements botpack.Repository.
func (r *Repository) SaveSetup(ctx context.Context, s botpack.Setup) error {
	published := s.Published
	if published == nil {
		published = map[string]bool{}
	}
	err := r.exec(ctx, "save bot setup", `INSERT INTO bot_setups (tenant_id, workspace_id, package_id, chosen, conversations, environments, while_working, turn_minutes, bot_can_ask, published, revision, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		ON CONFLICT (workspace_id) DO UPDATE SET package_id = EXCLUDED.package_id, chosen = EXCLUDED.chosen, conversations = EXCLUDED.conversations,
			environments = EXCLUDED.environments, while_working = EXCLUDED.while_working, turn_minutes = EXCLUDED.turn_minutes, bot_can_ask = EXCLUDED.bot_can_ask,
			published = EXCLUDED.published, revision = EXCLUDED.revision, updated_at = EXCLUDED.updated_at`,
		s.Tenant, s.Program, s.Package, s.Values, s.Conversations, s.Environments, s.WhileWorking, s.TurnMinutes, s.BotCanAsk, published, s.Revision, s.UpdatedAt)
	if err != nil {
		return err
	}
	if err := r.exec(ctx, "replace bot secrets", `DELETE FROM bot_secrets WHERE tenant_id = $1 AND workspace_id = $2`, s.Tenant, s.Program); err != nil {
		return err
	}
	for setting, x := range s.Secrets {
		sealed, err := r.box.Seal([]byte(x.Value))
		if err != nil {
			return errx.Wrap(err, "seal bot secret", errx.TypeInternal)
		}
		err = r.exec(ctx, "save bot secret", `INSERT INTO bot_secrets (tenant_id, workspace_id, setting, sealed, written_by) VALUES ($1,$2,$3,$4,$5)`,
			s.Tenant, s.Program, setting, sealed, x.By)
		if err != nil {
			return err
		}
	}
	return nil
}

// FindTenant implements botpack.Finder.
func (r *Repository) FindTenant(ctx context.Context, workspace identity.ProgramID) (identity.TenantID, error) {
	var tenant identity.TenantID
	err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT tenant_id FROM bot_setups WHERE workspace_id = $1`, workspace).Scan(&tenant)
	if err != nil {
		return tenant, found(err, "find tenant of bot")
	}
	return tenant, nil
}

// Revisions implements botpack.Repository.
func (r *Repository) Revisions(ctx context.Context, tenant identity.TenantID) (map[identity.ProgramID]int64, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT workspace_id, revision FROM bot_setups WHERE tenant_id = $1`, tenant)
	if err != nil {
		return nil, errx.Wrap(err, "list revisions of bots", errx.TypeInternal)
	}
	out := map[identity.ProgramID]int64{}
	var id identity.ProgramID
	var revision int64
	_, err = pgx.ForEachRow(rows, []any{&id, &revision}, func() error {
		out[id] = revision
		return nil
	})
	return out, errx.Wrap(err, "list revisions of bots", errx.TypeInternal)
}

// ForgetSetup implements botpack.Repository. The rest goes with the package.
func (r *Repository) ForgetSetup(ctx context.Context, tenant identity.TenantID, workspace identity.ProgramID) error {
	return r.exec(ctx, "delete bot setup", `DELETE FROM bot_packages WHERE tenant_id = $1 AND workspace_id = $2`, tenant, workspace)
}
