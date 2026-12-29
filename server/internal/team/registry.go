package team

import (
	"context"
	"regexp"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Limits of a team.
const (
	MaxTeamNameLen = 80
	MaxSlugLen     = 40
)

var (
	slugPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$`)
	notSlug     = regexp.MustCompile(`[^a-z0-9]+`)
)

// Team is one of the teams of this installation. People see it as a "server".
type Team struct {
	Tenant       identity.TenantID
	Organization identity.OrganizationID // what the identity provider calls it
	Slug         string                  // its address
	Name         string
	CreatedAt    time.Time
}

// Validate checks the team.
func (t Team) Validate() error {
	if t.Tenant.IsZero() || t.Organization.IsZero() || t.CreatedAt.IsZero() {
		return errx.Validation("tenant, organization and time are required")
	}
	if name := strings.TrimSpace(t.Name); name == "" || len([]rune(name)) > MaxTeamNameLen {
		return errx.Validation("name is required and at most 80 characters").WithDetail("field", "name")
	}
	if !slugPattern.MatchString(t.Slug) {
		return errx.Validation("the address must be 1-40 lowercase letters, digits or hyphens").WithDetail("field", "slug")
	}
	return nil
}

// SlugOf derives an address from a name. The result is valid, though it may be
// taken.
func SlugOf(name string) string {
	plain := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1 // the accent of the letter before it
		}
		return unicode.ToLower(r)
	}, norm.NFD.String(name))
	slug := strings.Trim(notSlug.ReplaceAllString(plain, "-"), "-")
	if len(slug) > MaxSlugLen {
		slug = strings.TrimRight(slug[:MaxSlugLen], "-")
	}
	if slug == "" {
		return "server"
	}
	return slug
}

// Member is someone who has been in a team.
type Member struct {
	Tenant   identity.TenantID
	User     identity.UserID
	JoinedAt time.Time
	LeftAt   *time.Time
	// RoleChangedAt is when their role last changed, nil if it never did.
	RoleChangedAt *time.Time
	// Barred is that another person took them out, so a link does not bring them
	// back.
	Barred bool
	// Guest is that they only find what they share a channel with. It says
	// nothing before they arrive.
	Guest bool
}

// Out reports whether the person left.
func (m Member) Out() bool { return m.LeftAt != nil }

// Visitor is someone with an account, whatever teams they are in. Name and
// Email may be empty.
type Visitor struct {
	User  identity.UserID
	Name  string
	Email string
}

// Validate checks the visitor.
func (v Visitor) Validate() error {
	if v.User.IsZero() {
		return errx.Validation("user is required")
	}
	return nil
}

// Place is a team and what someone may do in it.
type Place struct {
	Team
	Standing Standing
}

// Admission is a team someone has not left.
type Admission struct {
	Team
	// RoleChanged says that a token may still carry the permissions of an
	// earlier role.
	RoleChanged bool
}

// ErrNoTeam is the one answer for a team that does not exist and for one the
// person is not in.
func ErrNoTeam() error { return errx.NotFound("server not found") }

// Logo returns the picture of a team as a data URL, empty without one: whoever
// is invited may see it and has no way to ask for a file.
type Logo func(ctx context.Context, tenant identity.TenantID) (string, error)
