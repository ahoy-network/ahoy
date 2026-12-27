// Package iampg stores the provisioning result in Postgres.
package iampg

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/iam"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository implements iam.Repository.
type Repository struct {
	pool *pgxpool.Pool
	box  *secretbox.Box
}

var _ iam.Repository = (*Repository)(nil)

// New returns a Repository. Without a box it stores no secret and reads none.
func New(pool *pgxpool.Pool, box *secretbox.Box) *Repository {
	return &Repository{pool: pool, box: box}
}

type row struct {
	iam.Result
	Sealed string `json:"service_account_secret,omitempty"`
}

// Save upserts the result of a tenant.
func (r *Repository) Save(ctx context.Context, tenant identity.TenantID, result iam.Result) error {
	stored := row{Result: result}
	if secret := result.ServiceAccount.Secret; secret != "" {
		if r.box == nil {
			return errx.Internal("no key to seal the service account secret with")
		}
		sealed, err := r.box.SealString([]byte(secret))
		if err != nil {
			return errx.Wrap(err, "seal service account secret", errx.TypeInternal)
		}
		stored.Sealed = sealed
	}
	raw, err := json.Marshal(stored)
	if err != nil {
		return errx.Wrap(err, "encode provisioning result", errx.TypeInternal)
	}
	_, err = database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO iam_provisioning (tenant_id, result, updated_at) VALUES ($1,$2,$3)
		ON CONFLICT (tenant_id) DO UPDATE SET result = EXCLUDED.result, updated_at = EXCLUDED.updated_at`,
		tenant, raw, time.Now().UTC())
	return errx.Wrap(err, "save provisioning result", errx.TypeInternal)
}

// Find returns the stored result or NotFound.
func (r *Repository) Find(ctx context.Context, tenant identity.TenantID) (iam.Result, error) {
	var raw []byte
	err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT result FROM iam_provisioning WHERE tenant_id = $1`, tenant).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return iam.Result{}, errx.NotFound("identity provider not provisioned yet; run `ahoy-server bootstrap`")
	}
	if err != nil {
		return iam.Result{}, errx.Wrap(err, "find provisioning result", errx.TypeInternal)
	}
	var out row
	if err := json.Unmarshal(raw, &out); err != nil {
		return iam.Result{}, errx.Wrap(err, "decode provisioning result", errx.TypeInternal)
	}
	if out.Sealed != "" && r.box != nil {
		// Sealed with another key is the same as lost: bootstrap makes a new one.
		if secret, err := r.box.OpenString(out.Sealed); err == nil {
			out.ServiceAccount.Secret = string(secret)
		}
	}
	return out.Result, nil
}
