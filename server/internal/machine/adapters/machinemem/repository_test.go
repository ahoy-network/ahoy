package machinemem_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/machine"
	"github.com/ahoy-network/ahoy/server/internal/machine/adapters/machinemem"
	"github.com/ahoy-network/ahoy/server/internal/machine/machinetest"
)

func TestMemoryRepositoryContract(t *testing.T) {
	machinetest.RunRepositoryContract(t, func(*testing.T) machine.Repository { return machinemem.New() })
}
