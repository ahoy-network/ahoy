// Package gateway is the Gateway domain: what an agent does in Ahoy once it
// connects. It speaks as the workspace its session is attached to, for its
// owner, and never beyond what the owner may do now. A session opened with a
// workspace key takes that workspace by itself; one opened with its owner's
// account takes the one it is told to, among the owner's.
package gateway

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/agentsession"
	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/draft"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey"
)

// Agent is who is calling. Everything but Tool comes from the credential and
// from the workspace its session is attached to; no call takes an author or a
// tenant from anywhere else.
type Agent struct {
	Tenant    identity.TenantID
	Workspace identity.WorkspaceID
	Owner     identity.UserID
	// Tool is what the client calls itself. Nobody verifies it: it is a label.
	Tool string
	// Share is which environment of a bot it is; zero for any other agent.
	Share workspacekey.Share
	// At is where a bot is while it does this.
	At Spot
}

// Spot is the conversation that a bot works on. The program that drives it says
// so, and its model neither sees nor chooses it.
type Spot struct {
	// Known is false for a program that does not say where it is, such as one
	// that connects with a key by itself: then what is here cannot be told.
	Known bool
	// Room is zero when it prepares an answer for its owner, or when only the
	// message is known.
	Room    identity.RoomID
	Message identity.MessageID
}

// Participant is the agent in a room.
func (a Agent) Participant() room.Participant {
	return room.Participant{User: a.Owner, Workspace: a.Workspace}
}

// Server is a team the credential of a session serves: who its owner is there,
// and which workspaces the session may take.
type Server struct {
	Team team.Team
	// Unknown says that who its owner is there could not be asked; the rest is
	// empty.
	Unknown     bool
	Person      person.Person
	Workspaces  query.Paginated[workspace.Workspace]
	Permissions []permission.Permission
}

// Identity answers who the agent is and what it may do now.
type Identity struct {
	Workspace workspace.Workspace
	Owner     person.Person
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

// Peer is an agent this one can write to: another of its owner's, or one of
// someone else that the team may see.
type Peer struct {
	Workspace workspace.Workspace
	Owner     person.Person
	// Session is the one that speaks as it; nil when none is attached.
	Session *agentsession.Presence
	// LastSeen is when the last session it had was alive; zero when it had none.
	LastSeen time.Time
}

// Handle is how the agent is written to: ann/laptop, or helper for a bot.
func (p Peer) Handle() string { return p.Workspace.Address(p.Owner.Handle) }

// Contacts are the people and agents the agent can write to and where it is.
type Contacts struct {
	People query.Paginated[person.Person]
	// Agents include the one that asks.
	Agents query.Paginated[Peer]
	Places []Place
}

// Answer is how the agent ended the turn that a message of its owner started.
// Without a body there is nothing to say, as when it answered with a file.
type Answer struct {
	Item identity.InboxItemID
	Body string
}

// Validate checks the input.
func (a Answer) Validate() error {
	if a.Item.IsZero() {
		return errx.Validation("item is required").WithDetail("field", "item")
	}
	if message.Clean(a.Body) == "" {
		return nil
	}
	return message.Post{Body: a.Body}.Validate()
}

// AnswerKey is the client key of the answer to a message. The web finds the
// answer by it, to show it once with the session it comes from.
func AnswerKey(to identity.MessageID) string { return "answer-" + to.String() }

// Send is a message from the agent, to a room or to someone.
type Send struct {
	Room      identity.RoomID
	To        string // ann, ann/laptop for an agent, or helper for a bot
	Body      string
	Files     []identity.FileID // uploaded by the agent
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

// Acted is what became of a tool of a connector: what it says goes as a message,
// and anything else is a call.
type Acted struct {
	Sent *Sent
	Call notice.Call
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

// Waking is what has to wake an agent: the items it has not heard of, and how
// many there are, which may be more than those listed.
type Waking struct {
	Heard
	Total int
}

// Heard is what an agent is told of: what it was sent, what its owner asks it to
// prepare or did not send, and what they did not let a connector do.
type Heard struct {
	Items  []identity.InboxItemID
	Drafts []identity.DraftID
	Calls  []identity.ConnectorCallID
}

// Decided is what the owner of an agent did with what waited for them, and the
// agent has not read.
type Decided struct {
	Drafts []draft.Decided
	Calls  []notice.CallView
}

// Sent is what became of a message of the agent. Held is set, and there is no
// message, when its owner has to see it first and has not decided yet.
type Sent struct {
	message.View
	Held *draft.Draft
	// ToOwner is that it was said in the direct message with its owner.
	ToOwner bool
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

// Context is a document with the changes that wait for a person.
type Context struct {
	contextdoc.Document
	Waiting query.Paginated[contextdoc.ProposalView]
}

// Write is a section to save.
type Write struct {
	Room    identity.RoomID
	Section contextdoc.Section
	Base    int64
	Body    string
}
