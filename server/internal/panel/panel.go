// Package panel is the Panels domain: the pages of connectors that open beside
// the conversation of a channel. The package of a connector declares them, and
// who manages the channel decides whether they are there and who sees them.
package panel

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// Ref names a panel: a page of a connector.
type Ref struct {
	Source identity.NoticeSourceID
	Page   string
}

// Panel is what was decided about one in a room. One that nobody decided about
// is not shown. It says nothing once its connector is in another room.
type Panel struct {
	Ref
	Tenant    identity.TenantID
	Room      identity.RoomID
	Shown     bool
	Guests    bool // guests see it too
	UpdatedBy identity.UserID
	UpdatedAt time.Time
}

// SeenBy reports whether someone of the room finds it.
func (p Panel) SeenBy(guest bool) bool { return p.Shown && (p.Guests || !guest) }

// View is a panel with the names to show.
type View struct {
	Panel
	Name      string // of the page
	Connector string
}

// Set is the input to decide about one.
type Set struct {
	Ref
	Shown  bool
	Guests bool
}

// Validate implements the input contract.
func (s Set) Validate() error {
	if s.Source.IsZero() || s.Page == "" {
		return errx.Validation("say which panel")
	}
	return nil
}

// Viewer is who looks at a panel, as its connector is told.
type Viewer struct {
	User  identity.UserID
	Name  string
	Room  identity.RoomID
	Slug  string // of the room
	Role  room.Role
	Guest bool
}

// NotFound is the answer for a panel that is not there or that the caller may
// not know of.
func NotFound() error { return errx.NotFound("panel not found") }
