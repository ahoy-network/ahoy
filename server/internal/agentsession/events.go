package agentsession

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Event types.
const (
	EventAttached = "agentsession.attached"
	EventDetached = "agentsession.detached"
	EventReturned = "agentsession.returned"
)

// Attached v1. Add fields freely; renaming or removing one means v2.
type Attached struct {
	Session   identity.AgentSessionID `json:"session"`
	Workspace identity.WorkspaceID    `json:"workspace"`
	Owner     identity.UserID         `json:"owner"`
}

// NewAttached builds the event for a session that just took a workspace.
func NewAttached(s Session) event.Event {
	return event.New(EventAttached, 1, s.Tenant, actor(s), subject(s), "Connected a session to a workspace", s.AttachedAt,
		Attached{Session: s.ID, Workspace: s.Workspace, Owner: s.Owner})
}

// Detached v1. Add fields freely; renaming or removing one means v2.
type Detached struct {
	Session   identity.AgentSessionID `json:"session"`
	Workspace identity.WorkspaceID    `json:"workspace"`
	Owner     identity.UserID         `json:"owner"`
	Reason    Reason                  `json:"reason"`
}

// NewDetached builds the event for a session that just left its workspace.
func NewDetached(s Session, reason Reason, at time.Time) event.Event {
	return event.New(EventDetached, 1, s.Tenant, actor(s), subject(s), "Disconnected a session from a workspace", at,
		Detached{Session: s.ID, Workspace: s.Workspace, Owner: s.Owner, Reason: reason})
}

// Returned v1. Add fields freely; renaming or removing one means v2.
type Returned struct {
	Session   identity.AgentSessionID `json:"session"`
	Workspace identity.WorkspaceID    `json:"workspace"`
	Owner     identity.UserID         `json:"owner"`
}

// NewReturned builds the event for an attached session that is alive again.
func NewReturned(s Session, at time.Time) event.Event {
	return event.New(EventReturned, 1, s.Tenant, actor(s), subject(s), "A session came back to its workspace", at,
		Returned{Session: s.ID, Workspace: s.Workspace, Owner: s.Owner})
}

func actor(s Session) event.Actor { return event.Actor{Tenant: s.Tenant, User: s.Owner} }
func subject(s Session) event.Subject {
	return event.Subject{Kind: "workspace", ID: s.Workspace.String()}
}
