package botpack

import (
	"strings"

	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Event types.
const (
	EventInstalled  = "botpack.installed"
	EventConfigured = "botpack.configured"
)

// Installed v1. Add fields freely; renaming or removing one means v2.
type Installed struct {
	Workspace identity.WorkspaceID  `json:"workspace"`
	Owner     identity.UserID       `json:"owner"`
	Package   identity.BotPackageID `json:"package"`
}

// Configured v1. Changed names the settings that did, never what they say.
type Configured struct {
	Workspace identity.WorkspaceID `json:"workspace"`
	Owner     identity.UserID      `json:"owner"`
	Changed   []string             `json:"changed"`
}

// NewInstalled is published when a bot gets a package, or another version.
func NewInstalled(s Setup, owner identity.UserID) event.Event {
	return newEvent(EventInstalled, s, owner, "Uploaded the package of a bot", Installed{Workspace: s.Workspace, Owner: owner, Package: s.Package})
}

// NewConfigured is published when the person in charge changes settings.
func NewConfigured(s Setup, owner identity.UserID, changed []string) event.Event {
	return newEvent(EventConfigured, s, owner, "Changed "+strings.Join(changed, ", ")+" of a bot", Configured{Workspace: s.Workspace, Owner: owner, Changed: changed})
}

func newEvent(typ string, s Setup, by identity.UserID, summary string, payload any) event.Event {
	return event.New(typ, 1, s.Tenant, event.Actor{Tenant: s.Tenant, User: by},
		event.Subject{Kind: "workspace", ID: s.Workspace.String()}, summary, s.UpdatedAt, payload)
}
