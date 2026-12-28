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
)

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
