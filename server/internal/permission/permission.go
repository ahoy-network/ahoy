// Package permission is the single source of truth for Ahoy's permissions and
// roles. Bootstrap registers exactly this catalog in iamkit (resource prefix
// "ahoy"); handlers guard routes with these constants and never with string
// literals (enforced by an architecture test).
package permission

// Permission is an iamkit permission string, always "ahoy:<area>:<action>".
type Permission string

// Prefix is the iamkit resource prefix every permission starts with.
const Prefix = "ahoy"

const (
	WorkspaceRead  Permission = "ahoy:workspace:read"
	WorkspaceWrite Permission = "ahoy:workspace:write"
	RoomRead       Permission = "ahoy:room:read"
	RoomWrite      Permission = "ahoy:room:write"
	RoomAdmin      Permission = "ahoy:room:admin"
	MessageSend    Permission = "ahoy:message:send"
	ContextWrite   Permission = "ahoy:context:write"
	// TeamRead shows the team beyond the rooms one is in: its people, its agents
	// and its open rooms. Whoever is in a team without it is a guest.
	TeamRead Permission = "ahoy:team:read"
	// PeopleInvite brings new people to the team.
	PeopleInvite Permission = "ahoy:people:invite"
	// AdminAccess opens the Ahoy Admin area (web) and its API.
	AdminAccess Permission = "ahoy:admin:access"
)

// Described is a catalog entry: the permission and a human label.
type Described struct {
	Name  Permission
	Label string
}

// Catalog lists every permission of the Ahoy resource.
func Catalog() []Described {
	return []Described{
		{WorkspaceRead, "View workspaces"},
		{WorkspaceWrite, "Create and edit workspaces"},
		{RoomRead, "View rooms"},
		{RoomWrite, "Create rooms and post in them"},
		{RoomAdmin, "Administer rooms (settings, members)"},
		{MessageSend, "Send messages"},
		{ContextWrite, "Edit workspace and room context"},
		{TeamRead, "See the people, agents and open rooms of the team"},
		{PeopleInvite, "Invite new people to the team"},
		{AdminAccess, "Open the Ahoy Admin area"},
	}
}

// All returns every permission name.
func All() []Permission {
	out := make([]Permission, 0, len(Catalog()))
	for _, d := range Catalog() {
		out = append(out, d.Name)
	}
	return out
}

// Role is a named permission set registered as an iamkit role.
type Role struct {
	Name        string
	Permissions []Permission
}

const (
	RoleOwner    = "owner"
	RoleAdmin    = "admin"
	RoleMember   = "member"
	RoleObserver = "observer"
	RoleGuest    = "guest" // only the rooms they were put in
)

// Roles returns the roles Ahoy registers in iamkit.
func Roles() []Role {
	guest := []Permission{WorkspaceRead, WorkspaceWrite, RoomRead, RoomWrite, MessageSend, ContextWrite}
	member := append(append([]Permission{}, guest...), TeamRead)
	admin := append(append([]Permission{}, member...), RoomAdmin, PeopleInvite, AdminAccess)
	return []Role{
		{RoleOwner, All()},
		{RoleAdmin, admin},
		{RoleMember, member},
		{RoleObserver, []Permission{WorkspaceRead, RoomRead, TeamRead}},
		{RoleGuest, guest},
	}
}

// Valid reports whether p is a known permission.
func Valid(p Permission) bool {
	for _, d := range Catalog() {
		if d.Name == p {
			return true
		}
	}
	return false
}

// Strings converts permissions to plain strings (for the iamkit API).
func Strings(ps []Permission) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = string(p)
	}
	return out
}

// FromStrings keeps only the known permissions of raw (a token's claim may
// list permissions of other resources or future versions).
func FromStrings(raw []string) []Permission {
	out := make([]Permission, 0, len(raw))
	for _, s := range raw {
		if p := Permission(s); Valid(p) {
			out = append(out, p)
		}
	}
	return out
}
