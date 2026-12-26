package workspace

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
)

// Commands are the write operations offered to handlers and other modules.
type Commands interface {
	Create(ctx context.Context, tenant identity.TenantID, owner identity.UserID, input Create) (Workspace, error)
}

// Queries are the read operations offered to handlers and other modules.
// A workspace of another owner or tenant is NotFound, never Forbidden.
type Queries interface {
	Get(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID) (Workspace, error)
	List(ctx context.Context, tenant identity.TenantID, owner identity.UserID, page query.Pagination) (query.Paginated[Workspace], error)
}

// Repository is the persistence contract, used only by the service.
type Repository interface {
	Create(ctx context.Context, workspace Workspace) error
	Find(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID) (Workspace, error)
	List(ctx context.Context, tenant identity.TenantID, filter Filter, page query.Pagination) (query.Paginated[Workspace], error)
}
