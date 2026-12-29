package botrunpg_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/botrun"
	"github.com/ahoy-network/ahoy/server/internal/botrun/adapters/botrunpg"
	"github.com/ahoy-network/ahoy/server/internal/botrun/botruntest"
	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
)

func TestPostgresRepositoryContract(t *testing.T) {
	dbtest.URL(t) // skip cleanly when AHOY_TEST_DATABASE_URL is unset
	botruntest.RunRepositoryContract(t, func(t *testing.T, bots botruntest.Bots) botrun.Repository {
		pool := dbtest.Pool(t)
		for id, tenant := range bots {
			_, err := pool.Exec(t.Context(), `INSERT INTO workspaces (id, tenant_id, owner_id, handle, name, visibility, bot, created_at, updated_at)
				VALUES ($1, $2, gen_random_uuid(), 'bot', 'Bot', 'team', true, now(), now())`, id, tenant)
			if err != nil {
				t.Fatal(err)
			}
		}
		return botrunpg.New(pool)
	})
}
