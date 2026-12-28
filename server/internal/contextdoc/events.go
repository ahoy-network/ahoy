package contextdoc

import (
	"fmt"

	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Events do not carry the text: they are copied to the audit log, which more
// people may read.
const (
	EventChanged         = "context.changed"
	EventProposed        = "context.proposed"
	EventProposalDecided = "context.proposal_decided"
)

// Changed v1. Either Room or Workspace, with its Owner, is set. Add fields
// freely; renaming or removing one means v2.
type Changed struct {
	Room         identity.RoomID      `json:"room"`
	Workspace    identity.WorkspaceID `json:"workspace"`
	Owner        identity.UserID      `json:"owner"`
	Section      Section              `json:"section"`
	Version      int64                `json:"version"`
	RevertedFrom int64                `json:"reverted_from"`
	ApprovedBy   identity.UserID      `json:"approved_by"`
}

// NewChanged is published when v becomes the current version of its section in doc.
func NewChanged(doc Doc, v Version, a Access) event.Event {
	summary := fmt.Sprintf("Changed the %s section of %s", v.Section, a.Label)
	if v.RevertedFrom != 0 {
		summary = fmt.Sprintf("Brought back version %d of the %s section of %s", v.RevertedFrom, v.Section, a.Label)
	}
	subject := event.Subject{Kind: "room", ID: doc.Room.String()}
	if doc.Room.IsZero() {
		subject = event.Subject{Kind: "workspace", ID: doc.Workspace.String()}
	}
	by := event.Actor{Tenant: v.Author.Tenant, User: v.Author.User, Workspace: v.Author.Workspace}
	return event.New(EventChanged, 1, doc.Tenant, by, subject, summary, v.CreatedAt, Changed{
		Room: doc.Room, Workspace: doc.Workspace, Owner: a.Owner, Section: v.Section, Version: v.Number, RevertedFrom: v.RevertedFrom,
		ApprovedBy: v.ApprovedBy,
	})
}

// Proposed v1. Add fields freely; renaming or removing one means v2.
type Proposed struct {
	Room      identity.RoomID            `json:"room"`
	Proposal  identity.ContextProposalID `json:"proposal"`
	Workspace identity.WorkspaceID       `json:"workspace"` // of the agent
	Section   Section                    `json:"section"`
	Base      int64                      `json:"base"`
}

// NewProposed is published when an agent leaves p waiting for a person.
func NewProposed(doc Doc, p Proposal, a Access) event.Event {
	by := event.Actor{Tenant: p.Author.Tenant, User: p.Author.User, Workspace: p.Author.Workspace}
	return event.New(EventProposed, 1, doc.Tenant, by, event.Subject{Kind: "room", ID: doc.Room.String()},
		fmt.Sprintf("Proposed a change to the %s section of %s", p.Section, a.Label), p.CreatedAt, Proposed{
			Room: doc.Room, Proposal: p.ID, Workspace: p.Author.Workspace, Section: p.Section, Base: p.Base,
		})
}

// ProposalDecided v1. Version is zero when rejected. Add fields freely;
// renaming or removing one means v2.
type ProposalDecided struct {
	Room      identity.RoomID            `json:"room"`
	Proposal  identity.ContextProposalID `json:"proposal"`
	Workspace identity.WorkspaceID       `json:"workspace"` // of the agent
	Section   Section                    `json:"section"`
	State     ProposalState              `json:"state"`
	Version   int64                      `json:"version"`
}

// NewProposalDecided is published when a person approves or rejects p, a is
// what that person may do, or when p is withdrawn with its deleted agent.
func NewProposalDecided(doc Doc, p Proposal, a Access) event.Event {
	verb, by := "Rejected", event.Actor{Tenant: a.Tenant, User: p.DecidedBy}
	switch p.State {
	case ProposalApproved:
		verb = "Approved"
	case ProposalWithdrawn:
		verb, by = "Withdrew", event.Actor{Tenant: p.Author.Tenant, User: p.Author.User, Workspace: p.Author.Workspace}
	}
	at := p.CreatedAt
	if p.DecidedAt != nil {
		at = *p.DecidedAt
	}
	return event.New(EventProposalDecided, 1, doc.Tenant, by,
		event.Subject{Kind: "room", ID: doc.Room.String()},
		fmt.Sprintf("%s an agent's change to the %s section of %s", verb, p.Section, a.Label), at, ProposalDecided{
			Room: doc.Room, Proposal: p.ID, Workspace: p.Author.Workspace, Section: p.Section, State: p.State, Version: p.Version,
		})
}
