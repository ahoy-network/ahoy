package machinepg_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
	"github.com/ahoy-network/ahoy/server/internal/machine"
	"github.com/ahoy-network/ahoy/server/internal/machine/adapters/machinepg"
	"github.com/ahoy-network/ahoy/server/internal/machine/machinetest"
)

func TestPostgresRepositoryContract(t *testing.T) {
	dbtest.URL(t) // skip cleanly when AHOY_TEST_DATABASE_URL is unset
	machinetest.RunRepositoryContract(t, func(t *testing.T) machine.Repository { return machinepg.New(dbtest.Pool(t)) })
}
