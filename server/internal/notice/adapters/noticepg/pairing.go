package noticepg

import (
	"context"
	"errors"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/jackc/pgx/v5"
)

// Pairing implements notice.Repository.
func (r *Repository) Pairing(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID) (notice.Pairing, error) {
	var p notice.Pairing
	var sealed []byte
	err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT state, account, how, problem, code, code_until, wanted_until, said_at FROM notice_pairings
		WHERE tenant_id = $1 AND source_id = $2`, tenant, id).
		Scan(&p.State, &p.Account, &p.How, &p.Problem, &sealed, &p.CodeUntil, &p.WantedUntil, &p.SaidAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return notice.Pairing{}, nil
	}
	if plain, bad := r.box.Open(sealed); bad == nil {
		p.Code = string(plain)
	}
	return p, errx.Wrap(err, "find pairing", errx.TypeInternal)
}

// SavePairing implements notice.Repository.
func (r *Repository) SavePairing(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID, p notice.Pairing) error {
	var sealed []byte
	if p.Code != "" {
		var err error
		if sealed, err = r.box.Seal([]byte(p.Code)); err != nil {
			return errx.Wrap(err, "seal pairing code", errx.TypeInternal)
		}
	}
	return r.exec(ctx, "save pairing", `INSERT INTO notice_pairings (source_id, tenant_id, state, account, how, problem, code, code_until, said_at)
		SELECT id, tenant_id, $3, $4, $5, $6, $7, $8, $9 FROM notice_sources WHERE tenant_id = $1 AND id = $2
		ON CONFLICT (source_id) DO UPDATE SET state = EXCLUDED.state, account = EXCLUDED.account, how = EXCLUDED.how, problem = EXCLUDED.problem,
			code = EXCLUDED.code, code_until = EXCLUDED.code_until, said_at = EXCLUDED.said_at`,
		tenant, id, string(p.State), p.Account, p.How, p.Problem, sealed, p.CodeUntil, p.SaidAt)
}

// WantPairing implements notice.Repository.
func (r *Repository) WantPairing(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID, until time.Time) error {
	return r.exec(ctx, "want pairing", `UPDATE notice_pairings SET wanted_until = $3 WHERE tenant_id = $1 AND source_id = $2`, tenant, id, until)
}

// SeePairing implements notice.Repository.
func (r *Repository) SeePairing(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID, at time.Time) error {
	return r.exec(ctx, "see pairing", `UPDATE notice_pairings SET said_at = $3 WHERE tenant_id = $1 AND source_id = $2`, tenant, id, at)
}
