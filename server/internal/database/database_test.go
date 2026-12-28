package database_test

import (
	"context"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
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

func TestEraseTakesOneTenantAndEveryForeignKeyLetsIt(t *testing.T) {
	ctx, pool := context.Background(), dbtest.Pool(t)
	gone, stays := identity.NewTenantID(), identity.NewTenantID()
	for _, tenant := range []identity.TenantID{gone, stays} {
		for _, table := range []string{"people", "team_members"} {
			sql := `INSERT INTO people (tenant_id, user_id, organization_id, handle, name, email, created_at, last_seen_at) VALUES ($1, $2, $2, 'ann', '', '', now(), now())`
			if table == "team_members" {
				sql = `INSERT INTO team_members (tenant_id, user_id, joined_at) VALUES ($1, $2, now())`
			}
			if _, err := pool.Exec(ctx, sql, tenant, identity.NewUserID()); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := database.Erase(ctx, pool, gone, "team_members", "audit_events"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		table  string
		tenant identity.TenantID
		want   int
	}{{"people", gone, 0}, {"people", stays, 1}, {"team_members", gone, 1}, {"team_members", stays, 1}} {
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM `+c.table+` WHERE tenant_id = $1`, c.tenant).Scan(&n); err != nil || n != c.want {
			t.Errorf("%s: %d rows, want %d (%v)", c.table, n, c.want, err)
		}
	}
	var strict int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.referential_constraints
		WHERE constraint_schema = current_schema() AND delete_rule <> 'CASCADE'`).Scan(&strict); err != nil || strict != 0 {
		t.Fatalf("%d foreign keys do not cascade, which Erase needs (%v)", strict, err)
	}
}
