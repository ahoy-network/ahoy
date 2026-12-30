package workspace

import (
	"context"
	"time"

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
	// HandOver gives a bot to another person of the team, who is then in charge
	// of it. Only its owner may, and only a bot can be handed over (Business).
	HandOver(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID, to identity.UserID) error
	// Reassign is HandOver for an administrator of the team, for any bot of it.
	// Any other workspace is NotFound.
	Reassign(ctx context.Context, tenant identity.TenantID, admin identity.UserID, id identity.WorkspaceID, to identity.UserID) error
	// Remove is Delete for an administrator of the team, for any bot of it. Any
	// other workspace is NotFound.
	Remove(ctx context.Context, tenant identity.TenantID, admin identity.UserID, id identity.WorkspaceID) error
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
	Directory(ctx context.Context, tenant identity.TenantID, viewer identity.UserID, circle identity.Circle, page query.Pagination) (query.Paginated[Workspace], error)
	// GetVisible returns a workspace of any owner of the tenant when the team
	// may see it, and NotFound otherwise. The caller answers for what it does
	// with it.
	GetVisible(ctx context.Context, tenant identity.TenantID, id identity.WorkspaceID) (Workspace, error)
	// BotByHandle returns the bot the team calls that. The caller answers for
	// who may know about it.
	BotByHandle(ctx context.Context, tenant identity.TenantID, handle string) (Workspace, error)
	// Bots returns every bot of the team, by handle, to an administrator of it.
	Bots(ctx context.Context, tenant identity.TenantID, admin identity.UserID) ([]Listed, error)
}

// Repository is the persistence contract, used only by the service. A deleted
// workspace is NotFound to every method but FindMany.
type Repository interface {
	// Create is a Conflict when the owner has an agent with that handle. That of
	// a bot is one of the team: no person and no other bot may have it.
	Create(ctx context.Context, workspace Workspace) error
	Find(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID) (Workspace, error)
	// FindByHandle finds what the owner calls that: an agent of theirs before a
	// bot they are in charge of.
	FindByHandle(ctx context.Context, tenant identity.TenantID, owner identity.UserID, handle string) (Workspace, error)
	// FindBot finds a bot by its handle, whoever owns it.
	FindBot(ctx context.Context, tenant identity.TenantID, handle string) (Workspace, error)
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
	ListVisible(ctx context.Context, tenant identity.TenantID, viewer identity.UserID, circle identity.Circle, page query.Pagination) (query.Paginated[Workspace], error)
	// SetOwner gives the bot w, which says who owns it now, to another person and
	// shows it again. It is NotFound for one that is not a bot, is not w.Owner's
	// or was deleted.
	SetOwner(ctx context.Context, w Workspace, to identity.UserID, at time.Time) error
	// ListBots returns the bots of every owner, by handle.
	ListBots(ctx context.Context, tenant identity.TenantID) ([]Workspace, error)
	// FindVisible returns NotFound unless the workspace is visible to the team.
	FindVisible(ctx context.Context, tenant identity.TenantID, id identity.WorkspaceID) (Workspace, error)
	// SetOwnerAway takes the workspaces of an owner out of what the team sees.
	SetOwnerAway(ctx context.Context, tenant identity.TenantID, owner identity.UserID, away bool) error
}
