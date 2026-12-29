package team

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Event types. Other domains subscribe to them in bootstrap.
const (
	EventEntered     = "team.entered"
	EventCreated     = "team.created"
	EventRenamed     = "team.renamed"
	EventRoleChanged = "team.role_changed"
	EventLeft        = "team.left"
	EventReturned    = "team.returned"
	EventDeleted     = "team.deleted"

	EventArrived           = "team.arrived"
	EventDoorChanged       = "team.door_changed"
	EventInvitationMade    = "team.invitation_made"
	EventInvitationDecided = "team.invitation_decided"
	EventInvitationRevoked = "team.invitation_revoked"
	EventInvitationUsed    = "team.invitation_used"
)

// Arrived v1. Someone is in the team who was not a moment ago, for the first
// time or again.
type Arrived struct {
	User identity.UserID `json:"user"`
}

// DoorChanged v1.
type DoorChanged struct {
	Policy InvitePolicy `json:"policy"`
	Paused bool         `json:"paused"`
}

// InvitationMade v1. It never says the email.
type InvitationMade struct {
	Invitation identity.InvitationID `json:"invitation"`
	Kind       InvitationKind        `json:"kind"`
	State      InvitationState       `json:"state"`
}

// InvitationDecided v1.
type InvitationDecided struct {
	Invitation identity.InvitationID `json:"invitation"`
	InvitedBy  identity.UserID       `json:"invited_by"`
	Approved   bool                  `json:"approved"`
}

// InvitationWithdrawn v1.
type InvitationWithdrawn struct {
	Invitation identity.InvitationID `json:"invitation"`
	// TeamInvitation is the one of the identity provider it went with, which
	// rooms may share.
	TeamInvitation string `json:"team_invitation"`
}

// InvitationUsed v1. Rooms are the ones chosen for whoever used it.
type InvitationUsed struct {
	Invitation identity.InvitationID `json:"invitation"`
	User       identity.UserID       `json:"user"`
	InvitedBy  identity.UserID       `json:"invited_by"`
	Rooms      []identity.RoomID     `json:"rooms"`
}

func ofInvitation(i Invitation) event.Subject {
	return event.Subject{Kind: "team_invitation", ID: i.ID.String()}
}

// NewArrived is published along with whatever let someone in.
func NewArrived(tenant identity.TenantID, user identity.UserID, at time.Time) event.Event {
	return about(EventArrived, tenant, user, ofPerson(user), "Arrived in the server", at, Arrived{User: user})
}

// NewDoorChanged is published when an administrator changes how people get in.
func NewDoorChanged(tenant identity.TenantID, by identity.UserID, d Door, at time.Time) event.Event {
	summary := "Changed who may invite to " + string(d.Policy)
	if d.Paused {
		summary = "Paused the invitations"
	}
	return about(EventDoorChanged, tenant, by, ofTeam(tenant), summary, at, DoorChanged(d))
}

// NewInvitationMade is published for an invitation and for a proposal.
func NewInvitationMade(i Invitation) event.Event {
	summary := "Invited someone to the server"
	switch {
	case i.State == InvitationProposed:
		summary = "Proposed someone for the server"
	case i.Kind == InvitationLink:
		summary = "Made a link to the server"
	}
	return about(EventInvitationMade, i.Tenant, i.InvitedBy, ofInvitation(i), summary, i.CreatedAt,
		InvitationMade{Invitation: i.ID, Kind: i.Kind, State: i.State})
}

// NewInvitationDecided is published when an administrator decides a proposal.
func NewInvitationDecided(i Invitation, at time.Time) event.Event {
	approved, summary := i.State == InvitationOpen, "Declined a proposed invitation"
	if approved {
		summary = "Approved a proposed invitation"
	}
	return about(EventInvitationDecided, i.Tenant, i.DecidedBy, ofInvitation(i), summary, at,
		InvitationDecided{Invitation: i.ID, InvitedBy: i.InvitedBy, Approved: approved})
}

// NewInvitationRevoked is published when an invitation ends without being used,
// also when the person it was for says no.
func NewInvitationRevoked(i Invitation, by identity.UserID, at time.Time) event.Event {
	return about(EventInvitationRevoked, i.Tenant, by, ofInvitation(i), "Ended an invitation to the server", at,
		InvitationWithdrawn{Invitation: i.ID, TeamInvitation: i.ProviderID})
}

// NewInvitationUsed is published when user is in the team because of i.
func NewInvitationUsed(i Invitation, user identity.UserID, at time.Time) event.Event {
	rooms := i.Rooms
	if rooms == nil {
		rooms = []identity.RoomID{}
	}
	return about(EventInvitationUsed, i.Tenant, user, ofInvitation(i), "Used an invitation to the server", at,
		InvitationUsed{Invitation: i.ID, User: user, InvitedBy: i.InvitedBy, Rooms: rooms})
}

// Entered v1. Add fields freely; renaming or removing one means v2. Name and
// Email may be empty.
type Entered struct {
	User         identity.UserID         `json:"user"`
	Organization identity.OrganizationID `json:"organization"`
	Name         string                  `json:"name"`
	Email        string                  `json:"email"`
}

// NewEntered is published when someone who was already signed in enters a team
// for the first time.
func NewEntered(t Team, v Visitor, at time.Time) event.Event {
	return event.New(EventEntered, 1, t.Tenant, event.Actor{Tenant: t.Tenant, User: v.User},
		event.Subject{Kind: "person", ID: v.User.String()}, "Entered the server", at,
		Entered{User: v.User, Organization: t.Organization, Name: v.Name, Email: v.Email})
}

// Created v1.
type Created struct {
	Owner identity.UserID `json:"owner"`
}

// Renamed v1.
type Renamed struct {
	Name string `json:"name"`
}

// RoleChanged v1.
type RoleChanged struct {
	User identity.UserID `json:"user"`
	Role string          `json:"role"`
}

// Left v1. By is the person themselves unless someone took them out.
type Left struct {
	User identity.UserID `json:"user"`
	By   identity.UserID `json:"by"`
}

// Returned v1.
type Returned struct {
	User identity.UserID `json:"user"`
}

// Deleted v1.
type Deleted struct {
	Organization identity.OrganizationID `json:"organization"`
}

func about(typ string, tenant identity.TenantID, by identity.UserID, subject event.Subject, summary string, at time.Time, payload any) event.Event {
	return event.New(typ, 1, tenant, event.Actor{Tenant: tenant, User: by}, subject, summary, at, payload)
}

func ofTeam(t identity.TenantID) event.Subject { return event.Subject{Kind: "team", ID: t.String()} }
func ofPerson(u identity.UserID) event.Subject { return event.Subject{Kind: "person", ID: u.String()} }

// NewCreated is published when someone creates a team.
func NewCreated(t Team, owner identity.UserID) event.Event {
	return about(EventCreated, t.Tenant, owner, ofTeam(t.Tenant), "Created the server "+t.Name, t.CreatedAt, Created{Owner: owner})
}

// NewRenamed is published when t got its present name.
func NewRenamed(t Team, by identity.UserID, at time.Time) event.Event {
	return about(EventRenamed, t.Tenant, by, ofTeam(t.Tenant), "Renamed the server to "+t.Name, at, Renamed{Name: t.Name})
}

// NewRoleChanged is published when someone got another role.
func NewRoleChanged(tenant identity.TenantID, by, user identity.UserID, role string, at time.Time) event.Event {
	return about(EventRoleChanged, tenant, by, ofPerson(user), "Changed the role of someone to "+role, at, RoleChanged{User: user, Role: role})
}

// NewLeft is published when someone left a team or was taken out of it.
func NewLeft(tenant identity.TenantID, by, user identity.UserID, at time.Time) event.Event {
	summary := "Left the server"
	if by != user {
		summary = "Took someone out of the server"
	}
	return about(EventLeft, tenant, by, ofPerson(user), summary, at, Left{User: user, By: by})
}

// NewReturned is published when someone who had left is in the team again.
func NewReturned(tenant identity.TenantID, user identity.UserID, at time.Time) event.Event {
	return about(EventReturned, tenant, user, ofPerson(user), "Came back to the server", at, Returned{User: user})
}

// NewDeleted is published when the last person deletes a team.
func NewDeleted(t Team, by identity.UserID, at time.Time) event.Event {
	return about(EventDeleted, t.Tenant, by, ofTeam(t.Tenant), "Deleted the server", at, Deleted{Organization: t.Organization})
}
