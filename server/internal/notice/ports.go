package notice

import (
	"context"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
)

// Commands change who sends notices to a room. Only who manages the room may.
type Commands interface {
	// Create returns the secret, which cannot be read again.
	Create(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, input Create) (Issued, error)
	// Remove closes the address of a source. What it said stays.
	Remove(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, id identity.NoticeSourceID) error
	// Receive posts a notice sent to the address with that secret. It is
	// ErrUnknown for one that nobody has, and Forbidden when who let the source
	// in may no longer write in the room.
	Receive(ctx context.Context, secret string, input Send) error
}

// Queries read who sends notices to a room.
type Queries interface {
	// List returns the sources from the newest, to who manages the room.
	List(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, page query.Pagination) (query.Paginated[View], error)
}

// Repository persists sources. Another tenant's are NotFound.
type Repository interface {
	Create(ctx context.Context, source Source) error
	// Lock returns the source and holds it until the transaction ends.
	Lock(ctx context.Context, tenant identity.TenantID, in identity.RoomID, id identity.NoticeSourceID) (Source, error)
	Delete(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID) error
	FindByHash(ctx context.Context, tenant identity.TenantID, hash []byte) (Source, error)
	// Use writes down that the source was used, and returns how many times it
	// was in that minute of the clock.
	Use(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID, at time.Time) (int, error)
	List(ctx context.Context, tenant identity.TenantID, in identity.RoomID, page query.Pagination) (query.Paginated[Source], error)
}
