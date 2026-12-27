package workspacekeypg_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey/adapters/workspacekeypg"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey/workspacekeytest"
)

func TestPostgresRepositoryContract(t *testing.T) {
	dbtest.URL(t) // skip cleanly when AHOY_TEST_DATABASE_URL is unset
	workspacekeytest.RunRepositoryContract(t, func(t *testing.T, workspaces []workspacekeytest.Workspace) workspacekey.Repository {
		pool := dbtest.Pool(t)
		for _, w := range workspaces {
			if _, err := pool.Exec(t.Context(), `INSERT INTO workspaces (id, tenant_id, owner_id, handle, name, created_at, updated_at)
				VALUES ($1, $2, $3, $4, 'w', now(), now())`, w.ID, w.Tenant, w.Owner, "w-"+identity.NewWorkspaceID().String()[:8]); err != nil {
				t.Fatal(err)
			}
		}
		return workspacekeypg.New(pool)
	})
}
