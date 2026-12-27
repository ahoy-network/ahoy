package personmem_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/person/adapters/personmem"
	"github.com/ahoy-network/ahoy/server/internal/person/persontest"
)

func TestMemoryRepositoryContract(t *testing.T) {
	persontest.RunRepositoryContract(t, func(*testing.T) person.Repository { return personmem.New() })
}
