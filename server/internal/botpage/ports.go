package botpage

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/panel"
)

// Commands let people into the pages of bots.
type Commands interface {
	// Open returns the address of a page and a pass to it, for the person in
	// charge of the bot. It is NotFound to anyone else.
	Open(ctx context.Context, tenant identity.TenantID, owner identity.UserID, at botpack.PlacePage) (address, pass string, err error)
	// Enter changes a pass for a visit, which lasts longer.
	Enter(ctx context.Context, page Page, pass string) (visit string, err error)
	// Show returns a panel of a room and a token that says who looks at it. It
	// is NotFound to whoever does not see it.
	Show(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, ref panel.Ref) (Seen, error)
}

// Queries say what is on, and who is in.
type Queries interface {
	// Find returns the page that a host names.
	Find(ctx context.Context, host string) (Page, error)
	// Check is Forbidden for a visit of someone who is not in charge of the bot
	// now. Anyone gets into a public page, and into the page of a panel.
	Check(ctx context.Context, page Page, visit string) error
	// Viewer returns who a token of a panel is of. It is Forbidden once they do
	// not see that panel.
	Viewer(ctx context.Context, page Page, token string) (panel.Viewer, error)
}
