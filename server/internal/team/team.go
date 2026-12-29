// Package team answers who belongs to a team right now, and what each person
// may do in it. The identity provider owns that; a session only knows what was
// true when its token was issued.
package team

import (
	"slices"

	"github.com/ahoy-network/ahoy/server/internal/permission"
)

// Standing is someone's current place in the team.
type Standing struct {
	// Active is false for whoever left the team, was deactivated or was never
	// in it. They hold no permissions.
	Active      bool
	Permissions []permission.Permission
}

// Has reports whether the person is in the team and holds the permission.
func (s Standing) Has(p permission.Permission) bool {
	return s.Active && slices.Contains(s.Permissions, p)
}

// Guest reports whether the person only finds what they share a channel with.
func (s Standing) Guest() bool { return !s.Has(permission.TeamRead) }
