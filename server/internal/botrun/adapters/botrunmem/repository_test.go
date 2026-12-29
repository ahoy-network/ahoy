package botrunmem_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/botrun"
	"github.com/ahoy-network/ahoy/server/internal/botrun/adapters/botrunmem"
	"github.com/ahoy-network/ahoy/server/internal/botrun/botruntest"
)

func TestMemoryRepositoryContract(t *testing.T) {
	botruntest.RunRepositoryContract(t, func(*testing.T, botruntest.Bots) botrun.Repository { return botrunmem.New() })
}
