package notice

import (
	"maps"
	"slices"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Event types.
const (
	EventSourceCreated = "notice.source_created"
	EventSourceRemoved = "notice.source_removed"
	EventSourceAdopted = "notice.source_adopted"
	EventSourceChanged = "notice.source_changed"
	EventSourcePaired  = "notice.source_paired"
	EventSourceMoved   = "notice.source_moved"
	EventToolsChanged  = "notice.tools_changed"
	EventAgentLinked   = "notice.agent_linked"
	EventAgentUnlinked = "notice.agent_unlinked"
	EventCallRequested = "notice.call_requested"
	EventCallDecided   = "notice.call_decided"
)

// SourceCreated v1. Add fields freely; renaming or removing one means v2.
type SourceCreated struct {
	Source identity.NoticeSourceID `json:"source"`
	Room   identity.RoomID         `json:"room"`
	User   identity.UserID         `json:"user"`
}

// SourceRemoved v1. User is who had let it in.
type SourceRemoved struct {
	Source identity.NoticeSourceID `json:"source"`
	Room   identity.RoomID         `json:"room"`
	User   identity.UserID         `json:"user"`
}

// SourceAdopted v1. User answers for it now, and From did before.
type SourceAdopted struct {
	Source identity.NoticeSourceID `json:"source"`
	Room   identity.RoomID         `json:"room"`
	User   identity.UserID         `json:"user"`
	From   identity.UserID         `json:"from"`
}

// NewSourceAdopted is published when someone takes charge of a source.
func NewSourceAdopted(s Source, from identity.UserID, at time.Time) event.Event {
	return newEvent(EventSourceAdopted, s, s.CreatedBy, "Took charge of a connector of a channel", at,
		SourceAdopted{Source: s.ID, Room: s.Room, User: s.CreatedBy, From: from})
}

// SourceChanged v1. Fields are among recipe, events,
// signing_key and settings.
type SourceChanged struct {
	Source identity.NoticeSourceID `json:"source"`
	Room   identity.RoomID         `json:"room"`
	User   identity.UserID         `json:"user"`
	Fields []string                `json:"fields"`
}

// NewSourceChanged is published when by changes how a source is read.
func NewSourceChanged(s Source, by identity.UserID, fields []string, at time.Time) event.Event {
	return newEvent(EventSourceChanged, s, by, "Changed a connector of a channel", at,
		SourceChanged{Source: s.ID, Room: s.Room, User: by, Fields: fields})
}

// SourcePaired v1. Done is false when the account is no longer linked. It does
// not say which one it is.
type SourcePaired struct {
	Source identity.NoticeSourceID `json:"source"`
	Room   identity.RoomID         `json:"room"`
	Done   bool                    `json:"done"`
}

// NewSourcePaired is published when an app says that its account was linked, or
// that it no longer is.
func NewSourcePaired(s Source, done bool, at time.Time) event.Event {
	summary := "A connector is no longer linked to its account"
	if done {
		summary = "A connector was linked to its account"
	}
	return newEvent(EventSourcePaired, s, s.CreatedBy, summary, at, SourcePaired{Source: s.ID, Room: s.Room, Done: done})
}

// SourceMoved v1. User answers for it now, and is who moved it.
type SourceMoved struct {
	Source identity.NoticeSourceID `json:"source"`
	Room   identity.RoomID         `json:"room"`
	From   identity.RoomID         `json:"from"`
	User   identity.UserID         `json:"user"`
}

// NewSourceMoved is published when an administrator takes a source to another
// room, where it is now.
func NewSourceMoved(s Source, from identity.RoomID, at time.Time) event.Event {
	return newEvent(EventSourceMoved, s, s.CreatedBy, "Moved a connector to another channel", at,
		SourceMoved{Source: s.ID, Room: s.Room, From: from, User: s.CreatedBy})
}

// NewSourceCreated is published when someone lets a system into a room.
func NewSourceCreated(s Source) event.Event {
	return newEvent(EventSourceCreated, s, s.CreatedBy, "Let another system send notices to a channel", s.CreatedAt,
		SourceCreated{Source: s.ID, Room: s.Room, User: s.CreatedBy})
}

// NewSourceRemoved is published when by takes the system out.
func NewSourceRemoved(s Source, by identity.UserID, at time.Time) event.Event {
	return newEvent(EventSourceRemoved, s, by, "Stopped the notices of another system in a channel", at,
		SourceRemoved{Source: s.ID, Room: s.Room, User: s.CreatedBy})
}

// ToolsChanged v1. The source says what it can do, by itself.
type ToolsChanged struct {
	Source identity.NoticeSourceID `json:"source"`
	Room   identity.RoomID         `json:"room"`
	Tools  []string                `json:"tools"`
}

// AgentLinked v1. Tools are the ones the agent may use; none, and it only hears.
type AgentLinked struct {
	Source    identity.NoticeSourceID `json:"source"`
	Room      identity.RoomID         `json:"room"`
	Workspace identity.WorkspaceID    `json:"workspace"`
	Owner     identity.UserID         `json:"owner"`
	Tools     []string                `json:"tools"`
}

// AgentUnlinked v1.
type AgentUnlinked struct {
	Source    identity.NoticeSourceID `json:"source"`
	Room      identity.RoomID         `json:"room"`
	Workspace identity.WorkspaceID    `json:"workspace"`
	Owner     identity.UserID         `json:"owner"`
}

// CallRequested v1. The owner of the agent has to decide.
type CallRequested struct {
	Call      identity.ConnectorCallID `json:"call"`
	Source    identity.NoticeSourceID  `json:"source"`
	Room      identity.RoomID          `json:"room"`
	Workspace identity.WorkspaceID     `json:"workspace"`
	Owner     identity.UserID          `json:"owner"`
	Tool      string                   `json:"tool"`
}

// CallDecided v1.
type CallDecided struct {
	Call      identity.ConnectorCallID `json:"call"`
	Source    identity.NoticeSourceID  `json:"source"`
	Room      identity.RoomID          `json:"room"`
	Workspace identity.WorkspaceID     `json:"workspace"`
	Owner     identity.UserID          `json:"owner"`
	Tool      string                   `json:"tool"`
	Approved  bool                     `json:"approved"`
}

// NewToolsChanged is published when an app says that it can do something else.
func NewToolsChanged(s Source, at time.Time) event.Event {
	names := make([]string, len(s.Tools))
	for i, t := range s.Tools {
		names[i] = t.Name
	}
	return newEvent(EventToolsChanged, s, s.CreatedBy, "A connector changed its tools", at, ToolsChanged{Source: s.ID, Room: s.Room, Tools: names})
}

// NewAgentLinked is published when an agent is given what a source brings.
func NewAgentLinked(s Source, x Link, at time.Time) event.Event {
	return newEvent(EventAgentLinked, s, x.Owner, "Gave a connector to an agent", at,
		AgentLinked{Source: s.ID, Room: s.Room, Workspace: x.Workspace, Owner: x.Owner, Tools: slices.Sorted(maps.Keys(x.Grants))})
}

// NewAgentUnlinked is published when by takes it away.
func NewAgentUnlinked(s Source, x Link, by identity.UserID, at time.Time) event.Event {
	return newEvent(EventAgentUnlinked, s, by, "Took a connector away from an agent", at,
		AgentUnlinked{Source: s.ID, Room: s.Room, Workspace: x.Workspace, Owner: x.Owner})
}

// NewCallRequested is published when a call needs the owner of the agent.
func NewCallRequested(s Source, c Call) event.Event {
	return event.New(EventCallRequested, 1, s.Tenant, event.Actor{Tenant: s.Tenant, User: c.Owner, Workspace: c.Workspace},
		event.Subject{Kind: "connector_call", ID: c.ID.String()}, "An agent asked to use a tool of a connector", c.CreatedAt,
		CallRequested{Call: c.ID, Source: s.ID, Room: s.Room, Workspace: c.Workspace, Owner: c.Owner, Tool: c.Tool})
}

// NewCallDecided is published when the owner decides.
func NewCallDecided(s Source, c Call, approved bool) event.Event {
	summary := "Refused to let an agent use a tool of a connector"
	if approved {
		summary = "Let an agent use a tool of a connector"
	}
	return event.New(EventCallDecided, 1, s.Tenant, event.Actor{Tenant: s.Tenant, User: c.Owner},
		event.Subject{Kind: "connector_call", ID: c.ID.String()}, summary, c.UpdatedAt,
		CallDecided{Call: c.ID, Source: s.ID, Room: s.Room, Workspace: c.Workspace, Owner: c.Owner, Tool: c.Tool, Approved: approved})
}

func newEvent(typ string, s Source, by identity.UserID, summary string, at time.Time, payload any) event.Event {
	return event.New(typ, 1, s.Tenant, event.Actor{Tenant: s.Tenant, User: by},
		event.Subject{Kind: "notice_source", ID: s.ID.String()}, summary, at, payload)
}
