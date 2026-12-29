package teamfake

import (
	"context"
	"slices"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/team"
)

// Guests are the ones of a team where everybody else is a member.
type Guests []identity.UserID

var _ team.Guests = Guests(nil)

// IsGuest implements team.Guests.
func (g Guests) IsGuest(_ context.Context, _ identity.TenantID, user identity.UserID) (bool, error) {
	return slices.Contains(g, user), nil
}

// Guests implements team.Guests.
func (g Guests) Guests(context.Context, identity.TenantID) ([]identity.UserID, error) { return g, nil }
