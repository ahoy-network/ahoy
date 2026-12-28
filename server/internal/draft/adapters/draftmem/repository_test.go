package draftmem_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/draft"
	"github.com/ahoy-network/ahoy/server/internal/draft/adapters/draftmem"
	"github.com/ahoy-network/ahoy/server/internal/draft/drafttest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

func TestMemoryRepositoryContract(t *testing.T) {
	drafttest.RunRepositoryContract(t, func(*testing.T) (draft.Repository, func(identity.TenantID, identity.RoomID) identity.MessageID) {
		return draftmem.New(), func(identity.TenantID, identity.RoomID) identity.MessageID { return identity.NewMessageID() }
	})
}
