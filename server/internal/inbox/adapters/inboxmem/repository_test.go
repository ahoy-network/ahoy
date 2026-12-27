package inboxmem_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/inbox"
	"github.com/ahoy-network/ahoy/server/internal/inbox/adapters/inboxmem"
	"github.com/ahoy-network/ahoy/server/internal/inbox/inboxtest"
)

func TestMemoryRepositoryContract(t *testing.T) {
	inboxtest.RunRepositoryContract(t, func(*testing.T) (inbox.Repository, func(identity.TenantID, identity.RoomID) identity.MessageID) {
		return inboxmem.New(), func(identity.TenantID, identity.RoomID) identity.MessageID { return identity.NewMessageID() }
	})
}
