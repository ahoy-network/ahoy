package pushmem_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/push/adapters/pushmem"
	"github.com/ahoy-network/ahoy/server/internal/push/pushtest"
)

func TestMemoryRepositoryContract(t *testing.T) {
	pushtest.RunRepositoryContract(t, func(*testing.T) pushtest.Store { return pushmem.New() })
}
