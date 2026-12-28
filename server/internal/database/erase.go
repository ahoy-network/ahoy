package database

import (
	"context"
	"slices"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Erase deletes every row of a tenant except those of the tables in keep. It
// relies on every table having tenant_id and on every foreign key cascading.
func Erase(ctx context.Context, pool *pgxpool.Pool, tenant identity.TenantID, keep ...string) error {
	return NewRunner(pool).Do(ctx, func(ctx context.Context) error {
		rows, err := Q(ctx, pool).Query(ctx, `SELECT c.table_name FROM information_schema.columns c
			JOIN information_schema.tables t ON t.table_schema = c.table_schema AND t.table_name = c.table_name AND t.table_type = 'BASE TABLE'
			WHERE c.table_schema = current_schema() AND c.column_name = 'tenant_id' ORDER BY c.table_name`)
		if err != nil {
			return errx.Wrap(err, "list tables", errx.TypeInternal)
		}
		tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return errx.Wrap(err, "list tables", errx.TypeInternal)
		}
		for _, table := range tables {
			if slices.Contains(keep, table) {
				continue
			}
			if _, err := Q(ctx, pool).Exec(ctx, `DELETE FROM `+pgx.Identifier{table}.Sanitize()+` WHERE tenant_id = $1`, tenant); err != nil {
				return errx.Wrap(err, "erase "+table, errx.TypeInternal)
			}
		}
		return nil
	})
}
