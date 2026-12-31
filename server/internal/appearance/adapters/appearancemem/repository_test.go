package appearancemem_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/appearance/adapters/appearancemem"
	"github.com/ahoy-network/ahoy/server/internal/appearance/appearancetest"
)

func TestMemoryRepositoryContract(t *testing.T) {
	appearancetest.RunRepositoryContract(t, func(*testing.T) appearancetest.Store { return appearancemem.New() })
}
