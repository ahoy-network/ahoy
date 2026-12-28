package agentsession

import (
	"context"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Commands change which session speaks as a workspace.
type Commands interface {
	// Attach puts the session in the owner's workspace, taking the place of the
	// one that was there and leaving the one it was in. Repeating it changes
	// nothing. Someone else's workspace is NotFound.
	Attach(ctx context.Context, tenant identity.TenantID, owner identity.UserID, input Attach) (Attachment, error)
	// Active returns the session and notes that it is alive. NotFound when it is
	// in no workspace, as after another one took its place.
	Active(ctx context.Context, tenant identity.TenantID, ref Ref) (Session, error)
	// Report notes what the agent of the session is doing and that it is alive,
	// and tells whether that is a change. NotFound when it is in no workspace.
	Report(ctx context.Context, tenant identity.TenantID, ref Ref, state State) (session Session, changed bool, err error)
	// Detach takes the session out of its workspace. NotFound when it is in none.
	Detach(ctx context.Context, tenant identity.TenantID, ref Ref, reason Reason) (Session, error)
	// EndCredential takes out every session of the owner opened with a
	// credential that was revoked.
	EndCredential(ctx context.Context, tenant identity.TenantID, owner identity.UserID, credential Credential) error
	// EndOwner takes out every session of someone who left the team.
	EndOwner(ctx context.Context, tenant identity.TenantID, owner identity.UserID) error
	// EndWorkspace takes out the session of a workspace that was deleted, if
	// one is there.
	EndWorkspace(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID) error
}

// Queries read which sessions are attached.
type Queries interface {
	// List returns the sessions in the owner's workspaces, one per workspace at
	// most.
	List(ctx context.Context, tenant identity.TenantID, owner identity.UserID) ([]Presence, error)
	// Presence returns the sessions in the given workspaces, whoever owns them,
	// in no particular order. The caller answers for who may see the result.
	Presence(ctx context.Context, tenant identity.TenantID, workspaces []identity.WorkspaceID) ([]Presence, error)
}

// Repository persists attached sessions.
type Repository interface {
	// Lock holds the sessions of an owner until the transaction ends. A
	// workspace and whoever may take it have the same owner.
	Lock(ctx context.Context, tenant identity.TenantID, owner identity.UserID) error
	// Find returns NotFound for a session that is in no workspace.
	Find(ctx context.Context, tenant identity.TenantID, ref Ref) (Session, error)
	// List returns the owner's sessions, the latest attached first.
	List(ctx context.Context, tenant identity.TenantID, owner identity.UserID) ([]Session, error)
	// FindMany returns the sessions in the given workspaces, whoever owns them,
	// in no particular order.
	FindMany(ctx context.Context, tenant identity.TenantID, workspaces []identity.WorkspaceID) ([]Session, error)
	// Add returns Conflict when the workspace or the session is taken.
	Add(ctx context.Context, session Session) error
	// Remove takes the session out; one that is not there changes nothing.
	Remove(ctx context.Context, session Session) error
	// Renew moves the expiry forward, never back.
	Renew(ctx context.Context, tenant identity.TenantID, ref Ref, until time.Time) error
	// SetState replaces the state; a session that is not there changes nothing.
	SetState(ctx context.Context, tenant identity.TenantID, ref Ref, state State) error
}
