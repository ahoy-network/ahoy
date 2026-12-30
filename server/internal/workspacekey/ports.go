package workspacekey

import (
	"context"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
)

// Commands change the keys of a workspace. A workspace that is not the
// owner's, or a key that is not its, is NotFound.
type Commands interface {
	// Create returns the secret, which cannot be read again.
	Create(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID, input Create) (Issued, error)
	// Revoke stops the key from opening anything. Repeating it changes nothing.
	Revoke(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID, id identity.WorkspaceKeyID) (Key, error)
	// RevokeWorkspace stops every key of a workspace that was deleted.
	// Repeating it changes nothing.
	RevokeWorkspace(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID) error
	// Authenticate returns who a secret speaks for. Unauthorized for one that is
	// malformed, unknown or revoked, whichever it is.
	Authenticate(ctx context.Context, secret string) (Access, error)
}

// Queries read the keys of a workspace.
type Queries interface {
	// List returns the keys that work, from the newest.
	List(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID, page query.Pagination) (query.Paginated[Key], error)
}

// Repository persists keys. Another tenant's are NotFound.
type Repository interface {
	Create(ctx context.Context, key Key) error
	// Lock returns the key and holds it until the transaction ends.
	Lock(ctx context.Context, tenant identity.TenantID, workspace identity.WorkspaceID, id identity.WorkspaceKeyID) (Key, error)
	// Update stores the revocation.
	Update(ctx context.Context, key Key) error
	// FindByHash returns NotFound for a hash nobody holds.
	FindByHash(ctx context.Context, tenant identity.TenantID, hash []byte) (Key, error)
	// MarkUsed stores when the key was last used, unless a later use is stored.
	MarkUsed(ctx context.Context, tenant identity.TenantID, id identity.WorkspaceKeyID, at time.Time) error
	// List leaves out the revoked ones.
	List(ctx context.Context, tenant identity.TenantID, workspace identity.WorkspaceID, page query.Pagination) (query.Paginated[Key], error)
}
