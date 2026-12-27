package personpg_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/person/adapters/personpg"
	"github.com/ahoy-network/ahoy/server/internal/person/persontest"
)

func TestPostgresRepositoryContract(t *testing.T) {
	persontest.RunRepositoryContract(t, func(t *testing.T) person.Repository { return personpg.New(dbtest.Pool(t)) })
}
