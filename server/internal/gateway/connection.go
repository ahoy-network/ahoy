package gateway

import (
	"github.com/ahoy-network/ahoy/server/internal/agentsession"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/machine"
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
	// Name is the name of the key or of the machine.
	Name   string
	Tenant identity.TenantID
	Owner  identity.UserID
	// Only is the one workspace a key speaks for. An account has none: it may
	// take any of its person's.
	Only identity.WorkspaceID
	// Tool is what the client calls itself. Nobody verifies it: it is a label.
	Tool string
}

// WithKey returns the connection a workspace key opens.
func WithKey(a workspacekey.Access) Connection {
	return Connection{Key: a.Key, Name: a.Name, Tenant: a.Tenant, Owner: a.Owner, Only: a.Workspace}
}

// WithAccount returns the connection the account of a person opens.
func WithAccount(a machine.Access) Connection {
	return Connection{Machine: a.Machine, Name: a.Name, Tenant: a.Tenant, Owner: a.User}
}

// IsAccount reports whether it was opened with a person's account.
func (c Connection) IsAccount() bool { return c.Key.IsZero() }

// Ref names the session together with its credential.
func (c Connection) Ref() agentsession.Ref {
	return agentsession.Ref{ID: c.Session, Credential: agentsession.Credential{Machine: c.Machine, Key: c.Key}}
}

// Attachment is the workspace a session just took.
type Attachment struct {
	Workspace workspace.Workspace
	// Replaced says another session was there and no longer is.
	Replaced bool
}
