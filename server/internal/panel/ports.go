package panel

import (
	"context"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Commands decide about panels.
type Commands interface {
	// Set shows or hides a panel in a room, for who manages it.
	Set(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, input Set) (View, error)
	// Forget takes out what was decided about the panels of a connector before
	// it was moved to another room.
	Forget(ctx context.Context, tenant identity.TenantID, source identity.NoticeSourceID, moved time.Time) error
}

// Queries read panels.
type Queries interface {
	// List returns the panels that user finds in a room they are in. Who manages
	// it also gets the ones that are not shown.
	List(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID) ([]View, error)
	// See returns who user is for a panel of a room. It is NotFound when they do
	// not see it now.
	See(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, ref Ref) (Viewer, error)
	// Shown reports whether a panel is on in the room of its connector, for
	// another domain, which answers for who gets it.
	Shown(ctx context.Context, tenant identity.TenantID, ref Ref) (bool, error)
}

// Repository persists what was decided. Another tenant's is as if nobody had.
type Repository interface {
	// Save stores what was decided, in place of what there was, and reports
	// whether that changes anything.
	Save(ctx context.Context, p Panel) (bool, error)
	// List returns what was decided in a room.
	List(ctx context.Context, tenant identity.TenantID, in identity.RoomID) ([]Panel, error)
	// Forget deletes what was decided about a connector before that moment.
	Forget(ctx context.Context, tenant identity.TenantID, source identity.NoticeSourceID, before time.Time) error
}
