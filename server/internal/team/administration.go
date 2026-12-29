package team

import (
	"strings"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
)

// Colleague is someone who is in a team now. Name and Email are what the
// identity provider knows, and may be empty.
type Colleague struct {
	User  identity.UserID
	Name  string
	Email string
	Role  string // one of permission.Roles, or empty when they hold none
}

// Accepted is who joined with an invitation, and where.
type Accepted struct {
	User         identity.UserID
	Organization identity.OrganizationID
}

// Create is the input to create a team.
type Create struct{ Name string }

// Validate checks the input.
func (c Create) Validate() error { return validName(c.Name) }

// Rename is the input to rename a team. Its address stays.
type Rename struct{ Name string }

// Validate checks the input.
func (r Rename) Validate() error { return validName(r.Name) }

func validName(name string) error {
	if name = strings.TrimSpace(name); name == "" || len([]rune(name)) > MaxTeamNameLen {
		return errx.Validation("name is required and at most 80 characters").WithDetail("field", "name")
	}
	return nil
}

// ChangeRole is the input to change what someone is in a team. Its owner only
// changes when they leave.
type ChangeRole struct{ Role string }

// Validate checks the input.
func (c ChangeRole) Validate() error {
	if c.Role != permission.RoleAdmin && c.Role != permission.RoleMember && c.Role != permission.RoleGuest {
		return errx.Validation("role must be admin, member or guest").WithDetail("field", "role")
	}
	return nil
}

// Leave is the input to leave a team.
type Leave struct {
	// Heir is who becomes its owner, when the one who leaves is the only one.
	Heir identity.UserID
	// Delete says that the last person knows that the team goes with them.
	Delete bool
}

// MayManage reports whether someone may change the role of another person or
// take them out: the owner anyone, an administrator only who is neither.
func MayManage(by, of string) bool {
	switch by {
	case permission.RoleOwner:
		return true
	case permission.RoleAdmin:
		return of != permission.RoleOwner && of != permission.RoleAdmin
	}
	return false
}
