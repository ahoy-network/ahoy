package filepg_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/file/adapters/filepg"
	"github.com/ahoy-network/ahoy/server/internal/file/filetest"
)

func TestPostgresRepositoryContract(t *testing.T) {
	dbtest.URL(t) // skip cleanly when AHOY_TEST_DATABASE_URL is unset
	filetest.RunRepositoryContract(t, func(t *testing.T) file.Repository { return filepg.New(dbtest.Pool(t)) })
}
