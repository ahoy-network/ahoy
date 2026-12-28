// Package platformoss is the community edition of the platform ports:
// no billing, no quotas, signup by invitation.
package platformoss

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/platform"
	"github.com/ahoy-network/ahoy/server/internal/team"
)

// SingleTenant resolves every organization to one fixed tenant, for tests.
type SingleTenant struct{ Tenant platform.Tenant }

var _ platform.TenantResolver = SingleTenant{}

// Resolve implements platform.TenantResolver.
func (s SingleTenant) Resolve(context.Context, identity.OrganizationID) (platform.Tenant, error) {
	return s.Tenant, nil
}

// NoBilling reports no billing at all.
type NoBilling struct{}

var _ platform.Billing = NoBilling{}

// Status implements platform.Billing.
func (NoBilling) Status(context.Context, identity.TenantID) (platform.BillingStatus, error) {
	return platform.BillingStatus{Plan: platform.EditionCommunity, State: "none"}, nil
}

// UnlimitedPlans grants everything.
type UnlimitedPlans struct{}

var _ platform.Plans = UnlimitedPlans{}

// Current implements platform.Plans.
func (UnlimitedPlans) Current(context.Context, identity.TenantID) (platform.Plan, error) {
	return platform.Plan{Name: platform.EditionCommunity, Limits: map[platform.Resource]int{
		platform.ResourceWorkspace: platform.Unlimited,
	}}, nil
}

// Allow implements platform.Plans.
func (UnlimitedPlans) Allow(context.Context, identity.TenantID, platform.Resource, int) error {
	return nil
}

// AdminFounders lets whoever administers the first team create others.
type AdminFounders struct {
	First identity.TenantID
	Teams team.Queries
}

var _ platform.Founders = AdminFounders{}

// Allow implements platform.Founders.
func (f AdminFounders) Allow(ctx context.Context, user identity.UserID) error {
	st, err := f.Teams.Standing(ctx, f.First, user)
	if err != nil {
		return err
	}
	if !st.Has(permission.AdminAccess) {
		return errx.Forbidden("only an administrator of the first server can create others")
	}
	return nil
}

// InviteOnlySignup closes public signup; people join by invitation in iamkit.
type InviteOnlySignup struct{}

var _ platform.Signup = InviteOnlySignup{}

// Policy implements platform.Signup.
func (InviteOnlySignup) Policy(context.Context) (platform.SignupPolicy, error) {
	return platform.SignupPolicy{Open: false, Mode: "invitation"}, nil
}

// Register implements platform.Signup.
func (InviteOnlySignup) Register(context.Context, platform.SignupRequest) error {
	return errx.Business("signup is by invitation in the community edition")
}
