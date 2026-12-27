package workspace

import (
	"strings"

	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Event types.
const (
	EventCreated = "workspace.created"
	EventUpdated = "workspace.updated"
)

// Created v1. Add fields freely; renaming or removing one means v2.
type Created struct {
	Workspace identity.WorkspaceID `json:"workspace"`
	Owner     identity.UserID      `json:"owner"`
	Handle    string               `json:"handle"`
}

// NewCreated builds the event for a workspace its owner just created.
func NewCreated(w Workspace) event.Event {
	return event.New(EventCreated, 1, w.Tenant, event.Actor{Tenant: w.Tenant, User: w.Owner},
		event.Subject{Kind: "workspace", ID: w.ID.String()}, "Created workspace "+w.Handle, w.CreatedAt,
		Created{Workspace: w.ID, Owner: w.Owner, Handle: w.Handle})
}

// Updated v1. Changed names the fields that did.
type Updated struct {
	Workspace identity.WorkspaceID `json:"workspace"`
	Owner     identity.UserID      `json:"owner"`
	Changed   []string             `json:"changed"`
}

// NewUpdated builds the event for a workspace, already updated, its owner changed.
func NewUpdated(w Workspace, changed []string) event.Event {
	return event.New(EventUpdated, 1, w.Tenant, event.Actor{Tenant: w.Tenant, User: w.Owner},
		event.Subject{Kind: "workspace", ID: w.ID.String()}, "Changed "+strings.Join(changed, ", ")+" of workspace "+w.Handle, w.UpdatedAt,
		Updated{Workspace: w.ID, Owner: w.Owner, Changed: changed})
}
