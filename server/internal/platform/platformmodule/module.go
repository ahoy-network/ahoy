// Package platformmodule assembles the platform ports. ahoy-cloud replaces
// New's result (or calls NewWith) to plug real tenants, billing and quotas.
package platformmodule

import (
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/platform"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/team"
)

// Module is the set of platform ports the rest of Ahoy depends on.
type Module struct {
	Edition string
	Tenants platform.TenantResolver
	Billing platform.Billing
	Plans   platform.Plans
	Signup  platform.Signup
	// Founders says who may create a team.
	Founders platform.Founders
}

// Founders says who may create a team in the community edition: whoever
// administers the first one.
func Founders(first identity.TenantID, teams team.Queries) platform.Founders {
	return platformoss.AdminFounders{First: first, Teams: teams}
}

// New builds the community edition over the teams of this installation.
func New(tenants platform.TenantResolver, founders platform.Founders) Module {
	return Module{
		Edition: platform.EditionCommunity,
		Tenants: tenants, Founders: founders,
		Billing: platformoss.NoBilling{},
		Plans:   platformoss.UnlimitedPlans{},
		Signup:  platformoss.InviteOnlySignup{},
	}
}
