package agentsessionmem_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/agentsession"
	"github.com/ahoy-network/ahoy/server/internal/agentsession/adapters/agentsessionmem"
	"github.com/ahoy-network/ahoy/server/internal/agentsession/agentsessiontest"
)

func TestMemoryRepositoryContract(t *testing.T) {
	agentsessiontest.RunRepositoryContract(t, func(*testing.T, []agentsessiontest.Workspace) agentsession.Repository {
		return agentsessionmem.New()
	})
}
