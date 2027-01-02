package botturnpg_test

import (
	"fmt"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/botturn"
	"github.com/ahoy-network/ahoy/server/internal/botturn/adapters/botturnpg"
	"github.com/ahoy-network/ahoy/server/internal/botturn/botturntest"
	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

func TestContract(t *testing.T) {
	botturntest.RunRepositoryContract(t, func(t *testing.T, tenant identity.TenantID, rooms ...identity.RoomID) botturn.Repository {
		pool := dbtest.Pool(t)
		for i, id := range rooms {
			if _, err := pool.Exec(t.Context(), `INSERT INTO rooms (id, tenant_id, slug, name, visibility, join_policy, kind, created_at, updated_at)
				VALUES ($1, $2, $3, $3, 'team', 'open', 'room', now(), now())`, id, tenant, fmt.Sprintf("room-%d", i)); err != nil {
				t.Fatal(err)
			}
		}
		return botturnpg.New(pool)
	})
}
