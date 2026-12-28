package picturepg_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
	"github.com/ahoy-network/ahoy/server/internal/picture"
	"github.com/ahoy-network/ahoy/server/internal/picture/adapters/picturepg"
	"github.com/ahoy-network/ahoy/server/internal/picture/picturetest"
)

func TestPostgresRepositoryContract(t *testing.T) {
	dbtest.URL(t) // skip cleanly when AHOY_TEST_DATABASE_URL is unset
	picturetest.RunRepositoryContract(t, func(t *testing.T) picture.Repository {
		return picturepg.New(dbtest.Pool(t))
	})
}
