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

// Deleted v1. Members are gone with the room: no event for each.
type Deleted struct {
	Room identity.RoomID `json:"room"`
	Slug string          `json:"slug"`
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

// NewCreated is published when owner creates r.
func NewCreated(r Room, owner identity.UserID) event.Event {
	summary := "Created room " + r.Label()
	if r.Kind == KindDM {
		summary = "Opened " + r.Label()
	}
	return newEvent(EventCreated, r, owner, summary, r.CreatedAt, Created{Room: r.ID, Kind: r.Kind, Slug: r.Slug, Owner: owner})
}

// NewUpdated is published when the named settings of r, already updated, change.
func NewUpdated(r Room, by identity.UserID, changed []string) event.Event {
	return newEvent(EventUpdated, r, by, "Changed "+strings.Join(changed, ", ")+" of "+r.Label(), r.UpdatedAt,
		Updated{Room: r.ID, Slug: r.Slug, Visibility: r.Visibility, JoinPolicy: r.JoinPolicy, Changed: changed})
}

// NewDeleted is published when r is deleted.
func NewDeleted(r Room, by identity.UserID, at time.Time) event.Event {
	return newEvent(EventDeleted, r, by, "Deleted room #"+r.Slug, at, Deleted{Room: r.ID, Slug: r.Slug})
}

// NewTransferred is published when r passes from its owner to another person.
func NewTransferred(r Room, from, to identity.UserID, at time.Time) event.Event {
	return newEvent(EventTransferred, r, from, "Transferred room #"+r.Slug, at, Transferred{Room: r.ID, From: from, To: to})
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
