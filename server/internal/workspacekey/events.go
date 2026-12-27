package workspacekey

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Event types.
const (
	EventCreated = "workspacekey.created"
	EventRevoked = "workspacekey.revoked"
)

// Created v1. Add fields freely; renaming or removing one means v2.
type Created struct {
	Key       identity.WorkspaceKeyID `json:"key"`
	Workspace identity.WorkspaceID    `json:"workspace"`
	Owner     identity.UserID         `json:"owner"`
}

// NewCreated builds the event for a key its owner just made.
func NewCreated(k Key) event.Event {
	return event.New(EventCreated, 1, k.Tenant, event.Actor{Tenant: k.Tenant, User: k.Owner},
		event.Subject{Kind: "workspace_key", ID: k.ID.String()}, "Created a key for a workspace", k.CreatedAt,
		Created{Key: k.ID, Workspace: k.Workspace, Owner: k.Owner})
}

// Revoked v1. Add fields freely; renaming or removing one means v2.
type Revoked struct {
	Key       identity.WorkspaceKeyID `json:"key"`
	Workspace identity.WorkspaceID    `json:"workspace"`
	Owner     identity.UserID         `json:"owner"`
}

// NewRevoked builds the event for a key its owner just revoked.
func NewRevoked(k Key, at time.Time) event.Event {
	return event.New(EventRevoked, 1, k.Tenant, event.Actor{Tenant: k.Tenant, User: k.Owner},
		event.Subject{Kind: "workspace_key", ID: k.ID.String()}, "Revoked a key of a workspace", at,
		Revoked{Key: k.ID, Workspace: k.Workspace, Owner: k.Owner})
}
