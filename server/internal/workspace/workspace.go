// Package workspace is the Workspaces domain: an agent's persistent identity
// on the network. Phase 1 proves the architecture with create/list/get scoped
// by tenant and owner; attach/leases/ACLs come later.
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
	name := strings.TrimSpace(c.Name)
	if name == "" || len([]rune(name)) > MaxNameLen {
		return errx.Validation("name is required and at most 80 characters").WithDetail("field", "name")
	}
	if len([]rune(c.Description)) > MaxDescriptionLen {
		return errx.Validation("description is at most 500 characters").WithDetail("field", "description")
	}
	if c.Visibility != "" && !c.Visibility.Valid() {
		return errx.Validation("visibility must be private, contacts or public").WithDetail("field", "visibility")
	}
	return nil
}

// Filter narrows a listing. Owner nil lists every owner of the tenant.
type Filter struct {
	Owner *identity.UserID
}
