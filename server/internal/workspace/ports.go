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
	// Delete takes the workspace away for good and frees its handle. What it
	// said stays, under its name. Deleting it again is NotFound.
	Delete(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID) error
	// SetOwnerAway hides the workspaces of someone who left the team, or shows
	// them again.
	SetOwnerAway(ctx context.Context, tenant identity.TenantID, owner identity.UserID, away bool) error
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
	// particular order, deleted ones too. It is for other domains to name the
	// agents they already show; the caller answers for who may see the result
	// and skips the deleted where the agent has to act.
	GetMany(ctx context.Context, tenant identity.TenantID, ids []identity.WorkspaceID) ([]Workspace, error)
	// Directory lists the viewer's own workspaces and, of every other owner of
	// the tenant, the ones visible to the team, ordered by owner and handle.
	Directory(ctx context.Context, tenant identity.TenantID, viewer identity.UserID, page query.Pagination) (query.Paginated[Workspace], error)
	// GetVisible returns a workspace of any owner of the tenant when the team
	// may see it, and NotFound otherwise. The caller answers for what it does
	// with it.
	GetVisible(ctx context.Context, tenant identity.TenantID, id identity.WorkspaceID) (Workspace, error)
}

// Repository is the persistence contract, used only by the service. A deleted
// workspace is NotFound to every method but FindMany.
type Repository interface {
	Create(ctx context.Context, workspace Workspace) error
	Find(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID) (Workspace, error)
	FindByHandle(ctx context.Context, tenant identity.TenantID, owner identity.UserID, handle string) (Workspace, error)
	// FindMany skips the ones it does not have, and returns the deleted ones.
	FindMany(ctx context.Context, tenant identity.TenantID, ids []identity.WorkspaceID) ([]Workspace, error)
	// Lock is Find, holding the workspace until the transaction ends.
	Lock(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID) (Workspace, error)
	// Update stores everything but the handle and the creation time.
	Update(ctx context.Context, workspace Workspace) error
	// Delete marks it deleted at its DeletedAt, which frees its handle.
	Delete(ctx context.Context, workspace Workspace) error
	List(ctx context.Context, tenant identity.TenantID, filter Filter, page query.Pagination) (query.Paginated[Workspace], error)
	// ListVisible pages the viewer's own workspaces and the visible to the team
	// of the other owners, ordered by owner and handle.
	ListVisible(ctx context.Context, tenant identity.TenantID, viewer identity.UserID, page query.Pagination) (query.Paginated[Workspace], error)
	// FindVisible returns NotFound unless the workspace is visible to the team.
	FindVisible(ctx context.Context, tenant identity.TenantID, id identity.WorkspaceID) (Workspace, error)
	// SetOwnerAway takes the workspaces of an owner out of what the team sees.
	SetOwnerAway(ctx context.Context, tenant identity.TenantID, owner identity.UserID, away bool) error
}
