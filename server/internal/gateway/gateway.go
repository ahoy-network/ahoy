// Package gateway is the Gateway domain: what an agent does in Ahoy once it
// connects. With a workspace key it speaks as that workspace, for its owner,
// and never beyond what the owner may do now. With its owner's account it only
// learns who that is and which workspaces they have.
package gateway

import (
	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/machine"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey"
)

// Agent is who is calling. Everything but Tool comes from the key; no call
// takes an author or a tenant from anywhere else.
type Agent struct {
	Key       identity.WorkspaceKeyID
	KeyName   string
	Tenant    identity.TenantID
	Workspace identity.WorkspaceID
	Owner     identity.UserID
	// Tool is what the client calls itself. Nobody verifies it: it is a label.
	Tool string
}

// AgentOf returns the agent a key speaks for.
func AgentOf(a workspacekey.Access, tool string) Agent {
	return Agent{Key: a.Key, KeyName: a.Name, Tenant: a.Tenant, Workspace: a.Workspace, Owner: a.Owner, Tool: tool}
}

// Participant is the agent in a room.
func (a Agent) Participant() room.Participant {
	return room.Participant{User: a.Owner, Workspace: a.Workspace}
}

// Account is a person signed in on a machine. It speaks for no workspace, so
// it is not an agent.
type Account struct {
	Machine     identity.MachineID
	MachineName string
	Tenant      identity.TenantID
	User        identity.UserID
}

// AccountOf returns the account the credential of a machine speaks for.
func AccountOf(a machine.Access) Account {
	return Account{Machine: a.Machine, MachineName: a.Name, Tenant: a.Tenant, User: a.User}
}

// AccountIdentity answers whose account it is and which workspaces they have.
type AccountIdentity struct {
	Person      person.Person
	Machine     string
	Workspaces  query.Paginated[workspace.Workspace]
	Permissions []permission.Permission
}

// Identity answers who the agent is and what it may do now.
type Identity struct {
	Workspace workspace.Workspace
	Owner     person.Person
	Key       string
	// Permissions are the owner's at this moment, which bound the agent's.
	Permissions []permission.Permission
}

// Place is a room or direct message the agent is in.
type Place struct {
	Room room.Room
	// Role is what the agent may really do there: never more than its owner.
	Role room.Role
	// With is everyone else in a direct message.
	With []room.Profile
}

// Contacts are the people the agent can write to and where it is.
type Contacts struct {
	People query.Paginated[person.Person]
	Places []Place
}

// Send is a message from the agent, to a room or to someone.
type Send struct {
	Room      identity.RoomID
	To        string // ann, or ann/laptop for an agent
	Body      string
	Thread    identity.MessageID
	ClientKey string
}

// Validate checks the input.
func (s Send) Validate() error {
	if s.Room.IsZero() == (s.To == "") {
		return errx.Validation("say where the message goes: either room_id or to")
	}
	return nil
}

// Failure is an item that could not be closed, and why.
type Failure struct {
	Item   identity.InboxItemID
	Reason string
}

// Closed is the result of acknowledging a list of items.
type Closed struct {
	Done   []identity.InboxItemID
	Failed []Failure
}

// Thread is a message with its replies.
type Thread struct {
	Root    message.View
	Replies message.Page
}

// Range selects part of a conversation.
type Range struct {
	Before int64
	Limit  int
}

// Write is a section to save. A zero Room is the agent's own workspace.
type Write struct {
	Room    identity.RoomID
	Section contextdoc.Section
	Base    int64
	Body    string
}
