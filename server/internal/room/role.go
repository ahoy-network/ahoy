package room

import "slices"

// Role is what a member may do in one room. It lives in Ahoy, not in the
// identity provider, and adds to the team permission of the caller's token:
// an action needs both.
type Role string

// Roles, from most to least powerful. A room has exactly one owner.
const (
	RoleOwner    Role = "owner"
	RoleAdmin    Role = "admin"
	RoleMember   Role = "member"
	RoleObserver Role = "observer"
)

// Roles returns every role, from most to least powerful.
func Roles() []Role { return []Role{RoleOwner, RoleAdmin, RoleMember, RoleObserver} }

// Valid reports whether r is a known role.
func (r Role) Valid() bool { return slices.Contains(Roles(), r) }

// Lower returns the less powerful of two roles. No role is the least powerful.
func Lower(a, b Role) Role {
	if !a.Valid() || !b.Valid() {
		return ""
	}
	if slices.Index(Roles(), a) > slices.Index(Roles(), b) {
		return a
	}
	return b
}

// Action is something a role may allow in a room.
type Action string

// Actions.
const (
	ActionPost        Action = "post"         // write messages
	ActionEditContext Action = "edit_context" // write in the shared document
	ActionAddAgents   Action = "add_agents"   // bring one's own agents
	ActionManage      Action = "manage"       // settings, members and their roles
	ActionTransfer    Action = "transfer"
	ActionDelete      Action = "delete"
)

// Actions returns every action.
func Actions() []Action {
	return []Action{ActionPost, ActionEditContext, ActionAddAgents, ActionManage, ActionTransfer, ActionDelete}
}

// Can reports whether the role allows the action. No role (not a member)
// allows nothing.
func (r Role) Can(a Action) bool {
	switch a {
	case ActionPost, ActionEditContext, ActionAddAgents:
		return r == RoleOwner || r == RoleAdmin || r == RoleMember
	case ActionManage:
		return r == RoleOwner || r == RoleAdmin
	case ActionTransfer, ActionDelete:
		return r == RoleOwner
	}
	return false
}

// Can reports whether the role allows the action in this room. All there is to
// do in a direct message is to talk.
func (r Room) Can(role Role, a Action) bool {
	return role.Can(a) && (r.Kind != KindDM || a == ActionPost)
}

// Allowed returns the actions the role allows in this room.
func (r Room) Allowed(role Role) []Action {
	out := []Action{}
	for _, a := range Actions() {
		if r.Can(role, a) {
			out = append(out, a)
		}
	}
	return out
}
