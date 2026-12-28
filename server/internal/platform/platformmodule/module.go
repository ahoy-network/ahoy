// Package platformmodule assembles the platform ports. ahoy-cloud replaces
// New's result (or calls NewWith) to plug real tenants, billing and quotas.
package platformmodule

import (
	"github.com/ahoy-network/ahoy/server/internal/platform"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
)

// Module is the set of platform ports the rest of Ahoy depends on.
type Module struct {
	Edition string
	Tenants platform.TenantResolver
	Billing platform.Billing
	Plans   platform.Plans
	Signup  platform.Signup
}

// New builds the community edition over the teams of this installation.
func New(tenants platform.TenantResolver) Module {
	return Module{
		Edition: platform.EditionCommunity,
		Tenants: tenants,
		Billing: platformoss.NoBilling{},
		Plans:   platformoss.UnlimitedPlans{},
		Signup:  platformoss.InviteOnlySignup{},
	}
}
