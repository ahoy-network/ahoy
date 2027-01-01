package room

import (
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Event types.
const (
	EventCreated           = "room.created"
	EventUpdated           = "room.updated"
	EventDeleted           = "room.deleted"
	EventTransferred       = "room.transferred"
	EventMemberAdded       = "room.member_added"
	EventMemberRemoved     = "room.member_removed"
	EventMemberRoleChanged = "room.member_role_changed"
	EventAgentHearsChanged = "room.agent_hears_changed"
	EventAgentTrustChanged = "room.agent_trust_changed"
	EventInvitationCreated = "room.invitation_created"
	EventInvitationRevoked = "room.invitation_revoked"
	EventInvitationUsed    = "room.invitation_used"
	EventCreationChanged   = "room.creation_changed"
)

// Created v1. Owner is who opened it when it is a direct message, which nobody
// owns. Add fields freely; renaming or removing one means v2.
type Created struct {
	Room  identity.RoomID `json:"room"`
	Kind  Kind            `json:"kind"`
	Slug  string          `json:"slug"`
	Owner identity.UserID `json:"owner"`
}

// Updated v1. Changed names the settings that did.
type Updated struct {
	Room       identity.RoomID `json:"room"`
	Slug       string          `json:"slug"`
	Visibility Visibility      `json:"visibility"`
	JoinPolicy JoinPolicy      `json:"join_policy"`
	Changed    []string        `json:"changed"`
}

// Deleted v1. Members and invitations are gone with the room: no event for
// each. TeamInvitations are the ones to the team that the room was waiting for,
// and People who was in it.
type Deleted struct {
	Room            identity.RoomID   `json:"room"`
	Slug            string            `json:"slug"`
	TeamInvitations []string          `json:"team_invitations"`
	People          []identity.UserID `json:"people"`
}

// CreationChanged v1. People is how many were chosen.
type CreationChanged struct {
	Who    Creators `json:"who"`
	People int      `json:"people"`
}

// Transferred v1.
type Transferred struct {
	Room identity.RoomID `json:"room"`
	From identity.UserID `json:"from"`
	To   identity.UserID `json:"to"`
}

// MemberAdded v1. The owner of a new room comes in Created instead.
type MemberAdded struct {
	Room      identity.RoomID      `json:"room"`
	Member    identity.MemberID    `json:"member"`
	Kind      MemberKind           `json:"kind"`
	User      identity.UserID      `json:"user"`
	Workspace identity.WorkspaceID `json:"workspace"`
	Role      Role                 `json:"role"`
}

// MemberRemoved v1. A person's agents get one each.
type MemberRemoved struct {
	Room      identity.RoomID      `json:"room"`
	Member    identity.MemberID    `json:"member"`
	Kind      MemberKind           `json:"kind"`
	User      identity.UserID      `json:"user"`
	Workspace identity.WorkspaceID `json:"workspace"`
}

// MemberRoleChanged v1.
type MemberRoleChanged struct {
	Room      identity.RoomID      `json:"room"`
	Member    identity.MemberID    `json:"member"`
	Kind      MemberKind           `json:"kind"`
	User      identity.UserID      `json:"user"`
	Workspace identity.WorkspaceID `json:"workspace"`
	From      Role                 `json:"from"`
	To        Role                 `json:"to"`
}

// AgentHearsChanged v1.
type AgentHearsChanged struct {
	Room      identity.RoomID      `json:"room"`
	Member    identity.MemberID    `json:"member"`
	User      identity.UserID      `json:"user"`
	Workspace identity.WorkspaceID `json:"workspace"`
	From      Hears                `json:"from"`
	To        Hears                `json:"to"`
}

// AgentTrustChanged v1.
type AgentTrustChanged struct {
	Room      identity.RoomID      `json:"room"`
	Member    identity.MemberID    `json:"member"`
	User      identity.UserID      `json:"user"`
	Workspace identity.WorkspaceID `json:"workspace"`
	Trusted   bool                 `json:"trusted"`
}

// InvitationCreated v1.
type InvitationCreated struct {
	Room       identity.RoomID       `json:"room"`
	Invitation identity.InvitationID `json:"invitation"`
	Kind       InvitationKind        `json:"kind"`
	Role       Role                  `json:"role"`
}

// InvitationRevoked v1. TeamInvitation is the one to the team that Ahoy made
// for it, if any.
type InvitationRevoked struct {
	Room           identity.RoomID       `json:"room"`
	Invitation     identity.InvitationID `json:"invitation"`
	Kind           InvitationKind        `json:"kind"`
	TeamInvitation string                `json:"team_invitation"`
}

// InvitationUsed v1. MemberAdded comes with it.
type InvitationUsed struct {
	Room       identity.RoomID       `json:"room"`
	Invitation identity.InvitationID `json:"invitation"`
	Kind       InvitationKind        `json:"kind"`
	User       identity.UserID       `json:"user"`
}

// NewCreated is published when owner creates r.
func NewCreated(r Room, owner identity.UserID) event.Event {
	summary := "Created room " + r.Label()
	if r.Kind == KindDM {
		summary = "Opened " + r.Label()
	}
	return newEvent(EventCreated, r, owner, summary, r.CreatedAt, Created{Room: r.ID, Kind: r.Kind, Slug: r.Slug, Owner: owner})
}

// ByAgent is e when agent did it for its owner. A zero agent changes nothing.
func ByAgent(e event.Event, agent identity.WorkspaceID) event.Event {
	e.Actor.Workspace = agent
	return e
}

// NewUpdated is published when the named settings of r, already updated, change.
func NewUpdated(r Room, by identity.UserID, changed []string) event.Event {
	return newEvent(EventUpdated, r, by, "Changed "+strings.Join(changed, ", ")+" of "+r.Label(), r.UpdatedAt,
		Updated{Room: r.ID, Slug: r.Slug, Visibility: r.Visibility, JoinPolicy: r.JoinPolicy, Changed: changed})
}

// NewDeleted is published when r is deleted, with people in it and while it
// waited for others with those invitations to the team.
func NewDeleted(r Room, by identity.UserID, teamInvitations []string, people []identity.UserID, at time.Time) event.Event {
	return newEvent(EventDeleted, r, by, "Deleted room #"+r.Slug, at,
		Deleted{Room: r.ID, Slug: r.Slug, TeamInvitations: teamInvitations, People: people})
}

// NewCreationChanged is published when admin changes who creates rooms.
func NewCreationChanged(tenant identity.TenantID, admin identity.UserID, c Creation, at time.Time) event.Event {
	return event.New(EventCreationChanged, 1, tenant, event.Actor{Tenant: tenant, User: admin},
		event.Subject{Kind: "team", ID: tenant.String()}, "Changed who may create channels to "+string(c.Who), at,
		CreationChanged{Who: c.Who, People: len(c.People)})
}

// NewTransferred is published when r passes from its owner to another person.
// by is the owner, or an administrator of the team when the owner left it.
func NewTransferred(r Room, from, to, by identity.UserID, at time.Time) event.Event {
	summary := "Transferred room #" + r.Slug
	if by != from {
		summary += ", whose owner left the team"
	}
	return newEvent(EventTransferred, r, by, summary, at, Transferred{Room: r.ID, From: from, To: to})
}

// NewInvitationCreated is published when i, to r, is made.
func NewInvitationCreated(r Room, i Invitation) event.Event {
	summary := "Created an invitation link to "
	if i.Kind == InvitationEmail {
		summary = "Invited someone by email to "
	}
	return newEvent(EventInvitationCreated, r, i.InvitedBy, summary+r.Label()+" as "+string(i.Role), i.CreatedAt,
		InvitationCreated{Room: r.ID, Invitation: i.ID, Kind: i.Kind, Role: i.Role})
}

// NewInvitationRevoked is published when i, to r, is revoked.
func NewInvitationRevoked(r Room, i Invitation, by identity.UserID, at time.Time) event.Event {
	payload := InvitationRevoked{Room: r.ID, Invitation: i.ID, Kind: i.Kind}
	if i.Issued {
		payload.TeamInvitation = i.TeamInvitation
	}
	return newEvent(EventInvitationRevoked, r, by, "Revoked an invitation to "+r.Label(), at, payload)
}

// NewInvitationUsed is published when user enters r with i.
func NewInvitationUsed(r Room, i Invitation, user identity.UserID, at time.Time) event.Event {
	return newEvent(EventInvitationUsed, r, user, "Used an invitation to "+r.Label(), at,
		InvitationUsed{Room: r.ID, Invitation: i.ID, Kind: i.Kind, User: user})
}

// NewMemberAdded is published when m enters r, by themselves or not.
func NewMemberAdded(r Room, m Member) event.Event {
	summary := "Added " + noun(m) + " to " + r.Label() + " as " + string(m.Role)
	if m.Kind == KindPerson && m.AddedBy == m.User {
		summary = "Joined " + r.Label()
	}
	return newEvent(EventMemberAdded, r, m.AddedBy, summary, m.JoinedAt,
		MemberAdded{Room: r.ID, Member: m.ID, Kind: m.Kind, User: m.User, Workspace: m.Workspace, Role: m.Role})
}

// NewMemberRemoved is published when m leaves r, by themselves or not.
func NewMemberRemoved(r Room, m Member, by identity.UserID, at time.Time) event.Event {
	summary := "Removed " + noun(m) + " from " + r.Label()
	if m.Kind == KindPerson && by == m.User {
		summary = "Left " + r.Label()
	}
	return newEvent(EventMemberRemoved, r, by, summary, at,
		MemberRemoved{Room: r.ID, Member: m.ID, Kind: m.Kind, User: m.User, Workspace: m.Workspace})
}

// NewMemberRoleChanged is published when m, still with its old role, gets to.
func NewMemberRoleChanged(r Room, m Member, to Role, by identity.UserID, at time.Time) event.Event {
	return newEvent(EventMemberRoleChanged, r, by,
		"Changed the role of "+noun(m)+" in "+r.Label()+" from "+string(m.Role)+" to "+string(to), at,
		MemberRoleChanged{Room: r.ID, Member: m.ID, Kind: m.Kind, User: m.User, Workspace: m.Workspace, From: m.Role, To: to})
}

// NewAgentHearsChanged is published when the owner of m, an agent still with
// its old rule, changes what reaches it.
func NewAgentHearsChanged(r Room, m Member, to Hears, at time.Time) event.Event {
	return newEvent(EventAgentHearsChanged, r, m.User, "Changed what reaches an agent in "+r.Label(), at,
		AgentHearsChanged{Room: r.ID, Member: m.ID, User: m.User, Workspace: m.Workspace, From: m.Hears, To: to})
}

// NewAgentTrustChanged is published when the owner of m, an agent, says whether
// it writes there without their review.
func NewAgentTrustChanged(r Room, m Member, on bool, at time.Time) event.Event {
	summary := "Reviews again what an agent writes in "
	if on {
		summary = "Lets an agent write without review in "
	}
	return newEvent(EventAgentTrustChanged, r, m.User, summary+r.Label(), at,
		AgentTrustChanged{Room: r.ID, Member: m.ID, User: m.User, Workspace: m.Workspace, Trusted: on})
}

func noun(m Member) string {
	if m.Kind == KindAgent {
		return "an agent"
	}
	return "a person"
}

func newEvent(typ string, r Room, by identity.UserID, summary string, at time.Time, payload any) event.Event {
	return event.New(typ, 1, r.Tenant, event.Actor{Tenant: r.Tenant, User: by},
		event.Subject{Kind: "room", ID: r.ID.String()}, summary, at, payload)
}
