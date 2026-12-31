package bottool

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Event types.
const (
	EventAdded        = "bottool.added"
	EventRemoved      = "bottool.removed"
	EventRegistered   = "bottool.registered"
	EventConnected    = "bottool.connected"
	EventDisconnected = "bottool.disconnected"
)

// Changed v1 is the payload of added, removed and registered. Add fields freely; renaming or
// removing one means v2.
type Changed struct {
	Tool identity.BotToolID `json:"tool"`
	Name string             `json:"name"`
	Host string             `json:"host"`
	User identity.UserID    `json:"user"`
}

// Moved v1 is the payload of connected and disconnected. What the access is does
// not go in it.
type Moved struct {
	Tool      identity.BotToolID   `json:"tool"`
	Name      string               `json:"name"`
	Workspace identity.WorkspaceID `json:"workspace"`
	User      identity.UserID      `json:"user"`
}

func changed(typ, summary string, t Tool, by identity.UserID, at time.Time) event.Event {
	return event.New(typ, 1, t.Tenant, event.Actor{Tenant: t.Tenant, User: by}, event.Subject{Kind: "bot_tool", ID: t.ID.String()}, summary, at,
		Changed{Tool: t.ID, Name: t.Name, Host: t.Host(), User: by})
}

// NewAdded says that the bots of the team may be given a tool.
func NewAdded(t Tool) event.Event {
	return changed(EventAdded, "Added the tool "+t.Name+" for bots", t, t.AddedBy, t.AddedAt)
}

// NewRemoved says that no bot has it any more.
func NewRemoved(t Tool, by identity.UserID, at time.Time) event.Event {
	return changed(EventRemoved, "Removed the tool "+t.Name+" for bots", t, by, at)
}

// NewRegistered says that an administrator wrote with which app people sign in.
func NewRegistered(t Tool, by identity.UserID, at time.Time) event.Event {
	return changed(EventRegistered, "Changed the app to sign in to "+t.Name, t, by, at)
}

func moved(typ, summary string, t Tool, bot identity.WorkspaceID, by identity.UserID, at time.Time) event.Event {
	return event.New(typ, 1, t.Tenant, event.Actor{Tenant: t.Tenant, User: by}, event.Subject{Kind: "workspace", ID: bot.String()}, summary, at,
		Moved{Tool: t.ID, Name: t.Name, Workspace: bot, User: by})
}

// NewConnected says that a bot has a tool, or that its access changed.
func NewConnected(t Tool, bot identity.WorkspaceID, by identity.UserID, at time.Time) event.Event {
	return moved(EventConnected, "Connected a bot to "+t.Name, t, bot, by, at)
}

// NewDisconnected says that a bot does not have it any more.
func NewDisconnected(t Tool, bot identity.WorkspaceID, by identity.UserID, at time.Time) event.Event {
	return moved(EventDisconnected, "Disconnected a bot from "+t.Name, t, bot, by, at)
}
