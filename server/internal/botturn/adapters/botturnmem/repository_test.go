package botturnmem_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/botturn"
	"github.com/ahoy-network/ahoy/server/internal/botturn/adapters/botturnmem"
	"github.com/ahoy-network/ahoy/server/internal/botturn/botturntest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

func TestContract(t *testing.T) {
	botturntest.RunRepositoryContract(t, func(*testing.T, identity.TenantID, ...identity.RoomID) botturn.Repository { return botturnmem.New() })
}
