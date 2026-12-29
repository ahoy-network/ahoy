package connectedapppg_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/connectedapp"
	"github.com/ahoy-network/ahoy/server/internal/connectedapp/adapters/connectedapppg"
	"github.com/ahoy-network/ahoy/server/internal/connectedapp/connectedapptest"
	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
)

func TestPostgresRepositoryContract(t *testing.T) {
	dbtest.URL(t) // skip cleanly when AHOY_TEST_DATABASE_URL is unset
	connectedapptest.RunRepositoryContract(t, func(t *testing.T) connectedapp.Repository { return connectedapppg.New(dbtest.Pool(t)) })
}
