package database_test

import (
	"context"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
)

func TestMigrateIsIdempotentAndEveryTableHasTenantID(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.Pool(t) // already migrated once

	n, err := database.Migrate(ctx, pool)
	if err != nil || n != 0 {
		t.Fatalf("second run should apply nothing: n=%d err=%v", n, err)
	}
	if v, err := database.Version(ctx, pool); err != nil || v < 1 {
		t.Fatalf("version %d %v", v, err)
	}

	rows, err := pool.Query(ctx, `
		SELECT t.table_name FROM information_schema.tables t
		WHERE t.table_schema = current_schema() AND t.table_type = 'BASE TABLE' AND t.table_name <> 'goose_db_version'
		  AND NOT EXISTS (SELECT 1 FROM information_schema.columns c
		                  WHERE c.table_schema = t.table_schema AND c.table_name = t.table_name AND c.column_name = 'tenant_id')`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		_ = rows.Scan(&name)
		t.Errorf("table %s has no tenant_id (open core: every table is tenant-scoped)", name)
	}
}

func TestOpenFailsFastOnBadURL(t *testing.T) {
	if _, err := database.Open(context.Background(), "postgres://nobody@127.0.0.1:1/none?connect_timeout=1"); err == nil {
		t.Fatal("unreachable database must error")
	}
	if _, err := database.Open(context.Background(), "::not a url::"); err == nil {
		t.Fatal("malformed url must error")
	}
}
