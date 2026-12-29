package schedulemem_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/schedule/adapters/schedulemem"
	"github.com/ahoy-network/ahoy/server/internal/schedule/scheduletest"
)

func TestMemoryRepositoryContract(t *testing.T) {
	scheduletest.RunRepositoryContract(t, func(*testing.T, scheduletest.Rooms) scheduletest.Store { return schedulemem.New() })
}
