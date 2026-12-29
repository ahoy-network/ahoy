package botpage

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Commands let people into the pages of bots.
type Commands interface {
	// Open returns the address of a page and a pass to it, for the person in
	// charge of the bot. It is NotFound to anyone else.
	Open(ctx context.Context, tenant identity.TenantID, owner identity.UserID, at botpack.PlacePage) (address, pass string, err error)
	// Enter changes a pass for a visit, which lasts longer.
	Enter(ctx context.Context, page Page, pass string) (visit string, err error)
}

// Queries say what is on, and who is in.
type Queries interface {
	// Find returns the page that a host names.
	Find(ctx context.Context, host string) (Page, error)
	// Check is Forbidden for a visit of someone who is not in charge of the bot
	// now. Anyone gets into a public page.
	Check(ctx context.Context, page Page, visit string) error
}
