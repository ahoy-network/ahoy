// Package gatewaymodule assembles the gateway domain.
package gatewaymodule

import (
	"log/slog"

	"github.com/ahoy-network/ahoy/server/internal/agentsession"
	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/botturn"
	"github.com/ahoy-network/ahoy/server/internal/connectedapp"
	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/draft"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/gateway"
	"github.com/ahoy-network/ahoy/server/internal/gateway/adapters/gatewaymcp"
	"github.com/ahoy-network/ahoy/server/internal/gateway/gatewaysvc"
	"github.com/ahoy-network/ahoy/server/internal/inbox"
	"github.com/ahoy-network/ahoy/server/internal/live"
	"github.com/ahoy-network/ahoy/server/internal/machine"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
	"github.com/ahoy-network/ahoy/server/internal/sessionview"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey"
)

// Deps are the ports of the domains the gateway speaks through.
type Deps struct {
	Places        team.Places
	Sessions      agentsession.Commands
	Presence      agentsession.Queries
	Keys          workspacekey.Commands
	Machines      machine.Commands
	Limits        machine.Queries
	Apps          connectedapp.Commands
	SignIn        gatewaymcp.SignIn
	Workspaces    workspace.Queries
	Creating      workspace.Commands
	People        person.Queries
	Rooms         room.Queries
	DMs           room.AgentCommands
	Messages      message.Queries
	Posting       message.Commands
	Inbox         inbox.AgentQueries
	InboxCommands inbox.AgentCommands
	Drafts        draft.AgentQueries
	Drafting      draft.AgentCommands
	Uploading     file.Commands
	Connectors    notice.AgentTools
	Contexts      contextdoc.Queries
	Writing       contextdoc.Commands
	Live          live.Queries
	Notices       live.Commands
	Watching      sessionview.Queries
	Showing       sessionview.Commands
	Kits          bottool.Queries
	Trying        bottool.Commands
	Turning       botturn.Commands
	Passes        *secretbox.Box
	Log           *slog.Logger
}

// Module is the assembled domain.
type Module struct {
	Commands gateway.Commands
	Queries  gateway.Queries
	MCP      *gatewaymcp.Handler
}

// New wires the module.
func New(d Deps) Module {
	svc := gatewaysvc.New(gatewaysvc.Deps{
		Places: d.Places, Machines: d.Limits, Sessions: d.Sessions, Presence: d.Presence, Workspaces: d.Workspaces, Creating: d.Creating, People: d.People, Rooms: d.Rooms, DMs: d.DMs, Messages: d.Messages, Posting: d.Posting,
		Inbox: d.Inbox, InboxCommands: d.InboxCommands, Drafts: d.Drafts, Drafting: d.Drafting, Uploading: d.Uploading, Connectors: d.Connectors, Contexts: d.Contexts, Writing: d.Writing, Live: d.Live, Notices: d.Notices, Watching: d.Watching, Showing: d.Showing, Kits: d.Kits, Trying: d.Trying, Turning: d.Turning,
	})
	return Module{
		Commands: svc, Queries: svc,
		MCP: gatewaymcp.New(gatewaymcp.Deps{Keys: d.Keys, Machines: d.Machines, Apps: d.Apps, SignIn: d.SignIn, Commands: svc, Queries: svc, Passes: d.Passes, Log: d.Log}),
	}
}
