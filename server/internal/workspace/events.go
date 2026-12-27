package workspace

import (
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// EventCreated is published when a workspace is created.
const EventCreated = "workspace.created"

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
