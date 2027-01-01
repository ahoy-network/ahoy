package picture

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Commands change pictures.
type Commands interface {
	// Set gives the subject a picture. A person sets their own and those of
	// their agents; who may set the team's is decided by the route.
	Set(ctx context.Context, tenant identity.TenantID, user identity.UserID, subject Subject, input Upload) (Info, error)
	// SetMascot gives an agent of the user a mascot in the place of its picture.
	SetMascot(ctx context.Context, tenant identity.TenantID, user identity.UserID, workspace identity.WorkspaceID, input Mascot) (Info, error)
	// Remove takes it away, picture or mascot, under the same rules. Safe to repeat.
	Remove(ctx context.Context, tenant identity.TenantID, user identity.UserID, subject Subject) error
	// ForgetAgent drops the picture of a deleted workspace. Safe to repeat.
	ForgetAgent(ctx context.Context, tenant identity.TenantID, workspace identity.WorkspaceID) error
}

// Queries read pictures. The team's and those of people are for everyone in the
// team; an agent's, for its owner and, when the team may find it, for everyone.
type Queries interface {
	// List says which pictures the viewer may see.
	List(ctx context.Context, tenant identity.TenantID, viewer identity.UserID) ([]Info, error)
	// Get returns an image: a mascot has none, and List says all of it.
	Get(ctx context.Context, tenant identity.TenantID, viewer identity.UserID, subject Subject) (Picture, error)
}

// Repository persists pictures.
type Repository interface {
	// Save adds the picture, or replaces the one the subject had.
	Save(ctx context.Context, picture Picture) error
	// Delete reports whether there was one.
	Delete(ctx context.Context, tenant identity.TenantID, subject Subject) (bool, error)
	Find(ctx context.Context, tenant identity.TenantID, subject Subject) (Picture, error)
	// List returns what the tenant has, without its content.
	List(ctx context.Context, tenant identity.TenantID) ([]Info, error)
}
