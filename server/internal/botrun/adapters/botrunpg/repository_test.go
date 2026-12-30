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
	botruntest.RunRepositoryContract(t, func(t *testing.T) botrun.Repository { return botrunpg.New(dbtest.Pool(t)) })
}
