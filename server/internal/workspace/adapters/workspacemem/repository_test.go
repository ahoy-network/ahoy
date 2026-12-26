package workspacemem_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacemem"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacetest"
)

func TestMemoryRepositoryContract(t *testing.T) {
	workspacetest.RunRepositoryContract(t, func(*testing.T) workspace.Repository { return workspacemem.New() })
}
