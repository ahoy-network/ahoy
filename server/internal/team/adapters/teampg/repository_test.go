package teampg_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teampg"
	"github.com/ahoy-network/ahoy/server/internal/team/teamtest"
)

func TestPostgresRepositoryContract(t *testing.T) {
	dbtest.URL(t) // skip cleanly when AHOY_TEST_DATABASE_URL is unset
	teamtest.RunRepositoryContract(t, func(t *testing.T) team.Store { return teampg.New(dbtest.Pool(t)) })
}
