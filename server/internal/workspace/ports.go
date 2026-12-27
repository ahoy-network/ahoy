package workspace

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
)

// Commands are the write operations offered to handlers and other modules.
type Commands interface {
	Create(ctx context.Context, tenant identity.TenantID, owner identity.UserID, input Create) (Workspace, error)
	Update(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID, input Update) (Workspace, error)
}

// Queries are the read operations offered to handlers and other modules.
// A workspace of another owner or tenant is NotFound, never Forbidden.
type Queries interface {
	Get(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID) (Workspace, error)
	// GetByHandle returns the workspace owner calls handle. When owner is not
	// who asks, the caller answers for who may know about it.
	GetByHandle(ctx context.Context, tenant identity.TenantID, owner identity.UserID, handle string) (Workspace, error)
	List(ctx context.Context, tenant identity.TenantID, owner identity.UserID, page query.Pagination) (query.Paginated[Workspace], error)
	// GetMany returns the known ones among ids, whoever owns them, in no
	// particular order. It is for other domains to name the agents they
	// already show; the caller answers for who may see the result.
	GetMany(ctx context.Context, tenant identity.TenantID, ids []identity.WorkspaceID) ([]Workspace, error)
}

// Repository is the persistence contract, used only by the service.
type Repository interface {
	Create(ctx context.Context, workspace Workspace) error
	Find(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID) (Workspace, error)
	FindByHandle(ctx context.Context, tenant identity.TenantID, owner identity.UserID, handle string) (Workspace, error)
	// FindMany skips the ones it does not have.
	FindMany(ctx context.Context, tenant identity.TenantID, ids []identity.WorkspaceID) ([]Workspace, error)
	// Lock is Find, holding the workspace until the transaction ends.
	Lock(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID) (Workspace, error)
	// Update stores everything but the handle and the creation time.
	Update(ctx context.Context, workspace Workspace) error
	List(ctx context.Context, tenant identity.TenantID, filter Filter, page query.Pagination) (query.Paginated[Workspace], error)
}
