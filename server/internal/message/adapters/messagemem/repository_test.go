package messagemem_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/message/adapters/messagemem"
	"github.com/ahoy-network/ahoy/server/internal/message/messagetest"
)

func TestMemoryRepositoryContract(t *testing.T) {
	messagetest.RunRepositoryContract(t, func(*testing.T) (message.Repository, func(identity.TenantID, identity.RoomID)) {
		return messagemem.New(), func(identity.TenantID, identity.RoomID) {}
	})
}
