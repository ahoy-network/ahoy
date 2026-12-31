package bottoolmem_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/bottool/adapters/bottoolmem"
	"github.com/ahoy-network/ahoy/server/internal/bottool/bottooltest"
)

func TestMemoryRepositoryContract(t *testing.T) {
	bottooltest.RunRepositoryContract(t, func(*testing.T, ...bottooltest.Bot) bottool.Repository { return bottoolmem.New() })
}
