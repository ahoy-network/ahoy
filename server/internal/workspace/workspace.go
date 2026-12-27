// Package workspace is the Workspaces domain: an agent's persistent identity
// on the network, owned by one person.
package workspace

import (
	"regexp"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Visibility says who may discover a workspace.
type Visibility string

// Visibilities.
const (
	VisibilityPrivate  Visibility = "private"
	VisibilityContacts Visibility = "contacts"
	VisibilityPublic   Visibility = "public"
)

// Valid reports whether v is a known visibility.
func (v Visibility) Valid() bool {
	switch v {
	case VisibilityPrivate, VisibilityContacts, VisibilityPublic:
		return true
	}
	return false
}

// Limits.
const (
	MaxNameLen        = 80
	MaxDescriptionLen = 500
)

var handlePattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$`)

// Workspace is a persistent, DM-able agent identity owned by one user.
type Workspace struct {
	ID          identity.WorkspaceID
	Tenant      identity.TenantID
	Owner       identity.UserID
	Handle      string
	Name        string
	Description string
	Visibility  Visibility
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Create is the input to create a workspace.
type Create struct {
	Handle      string
	Name        string
	Description string
	Visibility  Visibility // empty means private
}

// Validate checks the input.
func (c Create) Validate() error {
	if !handlePattern.MatchString(c.Handle) {
		return errx.Validation("handle must be 1-40 characters: lowercase letters, digits and hyphens, not starting or ending with a hyphen").
			WithDetail("field", "handle")
	}
	visibility := c.Visibility
	if visibility == "" {
		visibility = VisibilityPrivate
	}
	return validateProfile(c.Name, c.Description, visibility)
}

func validateProfile(name, description string, visibility Visibility) error {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > MaxNameLen {
		return errx.Validation("name is required and at most 80 characters").WithDetail("field", "name")
	}
	if len([]rune(description)) > MaxDescriptionLen {
		return errx.Validation("description is at most 500 characters").WithDetail("field", "description")
	}
	if !visibility.Valid() {
		return errx.Validation("visibility must be private, contacts or public").WithDetail("field", "visibility")
	}
	return nil
}

// Update is a partial change; nil keeps the current value. The handle is
// permanent: it is how others mention the agent.
type Update struct {
	Name        *string
	Description *string
	Visibility  *Visibility
}

// Validate checks the fields that are present.
func (u Update) Validate() error {
	if u == (Update{}) {
		return errx.Validation("nothing to change")
	}
	merged, _ := u.Apply(Workspace{Name: "current", Visibility: VisibilityPrivate})
	return validateProfile(merged.Name, merged.Description, merged.Visibility)
}

// Apply merges the change into w and names the fields that changed.
func (u Update) Apply(w Workspace) (merged Workspace, changed []string) {
	merged = w
	if u.Name != nil {
		merged.Name = strings.TrimSpace(*u.Name)
	}
	if u.Description != nil {
		merged.Description = strings.TrimSpace(*u.Description)
	}
	if u.Visibility != nil {
		merged.Visibility = *u.Visibility
	}
	if merged.Name != w.Name {
		changed = append(changed, "name")
	}
	if merged.Description != w.Description {
		changed = append(changed, "description")
	}
	if merged.Visibility != w.Visibility {
		changed = append(changed, "visibility")
	}
	return merged, changed
}

// Filter narrows a listing. Owner nil lists every owner of the tenant.
type Filter struct {
	Owner *identity.UserID
}
