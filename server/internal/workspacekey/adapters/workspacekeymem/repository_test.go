package workspacekeymem_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/workspacekey"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey/adapters/workspacekeymem"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey/workspacekeytest"
)

func TestMemoryRepositoryContract(t *testing.T) {
	workspacekeytest.RunRepositoryContract(t, func(*testing.T, []workspacekeytest.Workspace) workspacekey.Repository { return workspacekeymem.New() })
}
