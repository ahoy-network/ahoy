package workspace

import (
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Event types.
const (
	EventCreated    = "workspace.created"
	EventUpdated    = "workspace.updated"
	EventDeleted    = "workspace.deleted"
	EventHandedOver = "workspace.handed_over"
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

// Deleted v1.
type Deleted struct {
	Workspace identity.WorkspaceID `json:"workspace"`
	Owner     identity.UserID      `json:"owner"`
	Handle    string               `json:"handle"`
}

// NewDeleted builds the event for a workspace, already deleted, that by took
// away: its owner or, for a bot, an administrator.
func NewDeleted(w Workspace, by identity.UserID) event.Event {
	at := w.UpdatedAt
	if w.DeletedAt != nil {
		at = *w.DeletedAt
	}
	return event.New(EventDeleted, 1, w.Tenant, event.Actor{Tenant: w.Tenant, User: by},
		event.Subject{Kind: "workspace", ID: w.ID.String()}, "Deleted workspace "+w.Handle, at,
		Deleted{Workspace: w.ID, Owner: w.Owner, Handle: w.Handle})
}

// HandedOver v1.
type HandedOver struct {
	Workspace identity.WorkspaceID `json:"workspace"`
	From      identity.UserID      `json:"from"`
	To        identity.UserID      `json:"to"`
	Handle    string               `json:"handle"`
}

// NewHandedOver builds the event for a bot that by gave from its owner to
// another person. w is as it was before.
func NewHandedOver(w Workspace, to, by identity.UserID, at time.Time) event.Event {
	return event.New(EventHandedOver, 1, w.Tenant, event.Actor{Tenant: w.Tenant, User: by},
		event.Subject{Kind: "workspace", ID: w.ID.String()}, "Handed over bot "+w.Handle, at,
		HandedOver{Workspace: w.ID, From: w.Owner, To: to, Handle: w.Handle})
}
