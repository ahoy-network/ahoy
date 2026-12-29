package gateway

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/agentsession"
	"github.com/ahoy-network/ahoy/server/internal/connectedapp"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/machine"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey"
)

// Connection is an open session and the credential it was opened with. It says
// whose the session is; which workspace it speaks as, if any, is asked on each
// call, because another session may take its place.
type Connection struct {
	Session identity.AgentSessionID
	Key     identity.WorkspaceKeyID
	Machine identity.MachineID
	App     identity.ConnectedAppID
	// Name is the name of the key, of the machine or of the app.
	Name  string
	Owner identity.UserID
	// Tenant is the one team the credential serves. A machine serves every team
	// of its owner unless they limited it, so it may have none: where the session
	// is, the workspace it is attached to says.
	Tenant identity.TenantID
	// Only is the one workspace a key speaks for. An account has none: it may
	// take any of its person's.
	Only identity.WorkspaceID
	// Share is which environment of a bot a key is for.
	Share workspacekey.Share
	// Since is when the session was attached, for whoever may only wait for the
	// messages of that attachment. Zero is any.
	Since time.Time
	// Tool is what the client calls itself. Nobody verifies it: it is a label.
	Tool string
}

// WithKey returns the connection a workspace key opens.
func WithKey(a workspacekey.Access) Connection {
	return Connection{Key: a.Key, Name: a.Name, Tenant: a.Tenant, Owner: a.Owner, Only: a.Workspace, Share: a.Share}
}

// WithAccount returns the connection the account of a person opens.
func WithAccount(a machine.Access) Connection {
	return Connection{Machine: a.Machine, Name: a.Name, Owner: a.User, Tenant: a.Only}
}

// WithApp returns the connection of an app the person signed in from. All its
// chats are one session, so they speak as the same workspace and a new one goes
// on as the last did. A plugin of Ahoy in the app says which chat it is, and then
// that is the session.
func WithApp(a connectedapp.Access) (Connection, error) {
	id, err := identity.ParseAgentSessionID(a.App.String())
	return Connection{Session: id, App: a.App, Name: a.Name, Tenant: a.Tenant, Owner: a.User}, err
}

// IsApp reports whether it was opened by an app the person signed in from.
func (c Connection) IsApp() bool { return !c.App.IsZero() }

// IsAccount reports whether it was opened with a person's account, on a machine
// or in an app.
func (c Connection) IsAccount() bool { return c.Key.IsZero() }

// Limited reports whether the owner limited the machine to one team.
func (c Connection) Limited() bool { return !c.Machine.IsZero() && !c.Tenant.IsZero() }

// Ref names the session together with its credential.
func (c Connection) Ref() agentsession.Ref {
	return agentsession.Ref{ID: c.Session, Credential: agentsession.Credential{Machine: c.Machine, Key: c.Key, App: c.App}}
}

// Pick names a workspace of the owner. Server is the address of a team, needed
// only when several could be meant.
type Pick struct {
	Server string
	Handle string
}

// Created is a workspace someone just added, and where.
type Created struct {
	Workspace workspace.Workspace
	Server    team.Team
}

// Attachment is the workspace a session just took.
type Attachment struct {
	Workspace workspace.Workspace
	Server    team.Team
	// Replaced says another session was there and no longer is.
	Replaced bool
	Since    time.Time
}
