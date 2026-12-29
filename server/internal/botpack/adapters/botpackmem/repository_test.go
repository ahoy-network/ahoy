package botpackmem_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/botpack/adapters/botpackmem"
	"github.com/ahoy-network/ahoy/server/internal/botpack/botpacktest"
)

func TestMemoryRepositoryContract(t *testing.T) {
	botpacktest.RunRepositoryContract(t, func(*testing.T, botpacktest.Bots) botpack.Store { return botpackmem.New() })
}
