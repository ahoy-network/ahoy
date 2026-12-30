package notice

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Thread is what a source says under one name: a pull request, an order. All of
// it goes in the thread of the message that came first.
type Thread struct {
	Tenant identity.TenantID
	Source identity.NoticeSourceID
	Room   identity.RoomID // only to reserve it
	Name   string
	// Opener is the client key of the message that begins it.
	Opener string
	// Message is that message; zero while it is being posted.
	Message   identity.MessageID
	CreatedAt time.Time
}
