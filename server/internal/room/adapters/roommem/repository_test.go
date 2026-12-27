package roommem_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/room/adapters/roommem"
	"github.com/ahoy-network/ahoy/server/internal/room/roomtest"
)

func TestMemoryRepositoryContract(t *testing.T) {
	roomtest.RunRepositoryContract(t, func(*testing.T) room.Repository { return roommem.New() })
}
