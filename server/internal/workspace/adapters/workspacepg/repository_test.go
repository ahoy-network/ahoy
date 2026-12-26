package workspacepg_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacepg"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacetest"
)

func TestPostgresRepositoryContract(t *testing.T) {
	dbtest.URL(t) // skip cleanly when AHOY_TEST_DATABASE_URL is unset
	workspacetest.RunRepositoryContract(t, func(t *testing.T) workspace.Repository {
		return workspacepg.New(dbtest.Pool(t))
	})
}

func TestPostgresRejectsInvalidVisibility(t *testing.T) {
	pool := dbtest.Pool(t)
	_, err := pool.Exec(t.Context(), `INSERT INTO workspaces (id, tenant_id, owner_id, handle, name, visibility, created_at, updated_at)
		VALUES (gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), 'x', 'x', 'bogus', now(), now())`)
	if err == nil {
		t.Fatal("the CHECK constraint should reject an unknown visibility")
	}
}
