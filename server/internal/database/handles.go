package database

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ClaimHandle takes a name that the people and the bots of a team share. It
// reports false, without failing the transaction, when someone has it.
func ClaimHandle(ctx context.Context, pool *pgxpool.Pool, tenant identity.TenantID, handle string) (bool, error) {
	tag, err := Q(ctx, pool).Exec(ctx, `INSERT INTO handles (tenant_id, handle) VALUES ($1, $2) ON CONFLICT DO NOTHING`, tenant, handle)
	if err != nil {
		return false, errx.Wrap(err, "claim handle", errx.TypeInternal)
	}
	return tag.RowsAffected() == 1, nil
}

// ReleaseHandle frees a name for anyone else.
func ReleaseHandle(ctx context.Context, pool *pgxpool.Pool, tenant identity.TenantID, handle string) error {
	_, err := Q(ctx, pool).Exec(ctx, `DELETE FROM handles WHERE tenant_id = $1 AND handle = $2`, tenant, handle)
	return errx.Wrap(err, "release handle", errx.TypeInternal)
}
