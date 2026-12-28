package teammem_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teammem"
	"github.com/ahoy-network/ahoy/server/internal/team/teamtest"
)

func TestMemoryRepositoryContract(t *testing.T) {
	teamtest.RunRepositoryContract(t, func(*testing.T) team.Store { return teammem.New() })
}
