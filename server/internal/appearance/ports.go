package appearance

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Commands change how Ahoy looks for a person.
type Commands interface {
	// Choose is for every team of theirs, whichever they are in.
	Choose(ctx context.Context, tenant identity.TenantID, user identity.UserID, a Appearance) error
}

// Queries read a person's own.
type Queries interface {
	// Of is that of Ahoy for someone who chose nothing.
	Of(ctx context.Context, user identity.UserID) (Appearance, error)
}

// Repository persists what people chose.
type Repository interface {
	// Save replaces what they had, wherever they chose it.
	Save(ctx context.Context, tenant identity.TenantID, user identity.UserID, a Appearance) error
}

// Finder reads across teams: what a person chose is of the person.
type Finder interface {
	// Find returns the zero Appearance for someone who chose nothing.
	Find(ctx context.Context, user identity.UserID) (Appearance, error)
}
