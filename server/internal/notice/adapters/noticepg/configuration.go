package noticepg

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/setting"
	"github.com/jackc/pgx/v5"
)

// Configuration implements notice.Repository.
func (r *Repository) Configuration(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID) (notice.Configuration, error) {
	var c notice.Configuration
	var sealed []byte
	err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT specs, chosen, secrets, problems, revision, taken, at, seen_at FROM notice_settings
		WHERE tenant_id = $1 AND source_id = $2`, tenant, id).
		Scan(&c.Specs, &c.Chosen, &sealed, &c.Problems, &c.Revision, &c.Taken, &c.At, &c.SeenAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return notice.Configuration{}, nil
	}
	if err != nil {
		return c, errx.Wrap(err, "find connector settings", errx.TypeInternal)
	}
	// Another AHOY_SESSION_SECRET opens none: someone writes them again.
	if plain, bad := r.box.Open(sealed); bad == nil && len(plain) > 0 {
		secrets := map[string]string{}
		if err := json.Unmarshal(plain, &secrets); err != nil {
			return c, errx.Wrap(err, "read connector secrets", errx.TypeInternal)
		}
		maps.Copy(c.Chosen, secrets)
	}
	return c, nil
}

// SaveConfiguration implements notice.Repository.
func (r *Repository) SaveConfiguration(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID, c notice.Configuration) error {
	chosen, secrets := map[string]string{}, map[string]string{}
	maps.Copy(chosen, c.Chosen)
	for _, s := range c.Specs {
		if value, ok := chosen[s.ID]; ok && s.Type == setting.Secret {
			secrets[s.ID] = value
			delete(chosen, s.ID)
		}
	}
	var sealed []byte
	if len(secrets) > 0 {
		plain, err := json.Marshal(secrets)
		if err != nil {
			return errx.Wrap(err, "write connector secrets", errx.TypeInternal)
		}
		if sealed, err = r.box.Seal(plain); err != nil {
			return errx.Wrap(err, "seal connector secrets", errx.TypeInternal)
		}
	}
	problems := map[string]string{}
	maps.Copy(problems, c.Problems)
	return r.exec(ctx, "save connector settings", `INSERT INTO notice_settings (source_id, tenant_id, specs, chosen, secrets, problems, revision, at)
		SELECT id, tenant_id, $3, $4, $5, $6, $7, $8 FROM notice_sources WHERE tenant_id = $1 AND id = $2
		ON CONFLICT (source_id) DO UPDATE SET specs = EXCLUDED.specs, chosen = EXCLUDED.chosen, secrets = EXCLUDED.secrets,
			problems = EXCLUDED.problems, revision = EXCLUDED.revision, at = EXCLUDED.at`,
		tenant, id, append([]setting.Spec{}, c.Specs...), chosen, sealed, problems, c.Revision, c.At)
}

// SeeConfiguration implements notice.Repository.
func (r *Repository) SeeConfiguration(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID, revision int64, at time.Time) error {
	return r.exec(ctx, "see connector settings", `UPDATE notice_settings SET seen_at = $4, taken = CASE WHEN revision = $3 THEN revision ELSE taken END
		WHERE tenant_id = $1 AND source_id = $2`, tenant, id, revision, at)
}
