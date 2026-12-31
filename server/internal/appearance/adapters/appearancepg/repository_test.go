package appearancepg_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/appearance/adapters/appearancepg"
	"github.com/ahoy-network/ahoy/server/internal/appearance/appearancetest"
	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
)

func TestPostgresRepositoryContract(t *testing.T) {
	dbtest.URL(t) // skip cleanly when AHOY_TEST_DATABASE_URL is unset
	appearancetest.RunRepositoryContract(t, func(t *testing.T) appearancetest.Store { return appearancepg.New(dbtest.Pool(t)) })
}
