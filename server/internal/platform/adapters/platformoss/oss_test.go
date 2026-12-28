package platformoss_test

import (
	"context"
	"errors"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/platform"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/platform/platformmodule"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teamfake"
)

func TestCommunityEdition(t *testing.T) {
	ctx := context.Background()
	tenant := platform.Tenant{ID: identity.NewTenantID(), Name: "Solo"}
	boss, member := identity.NewUserID(), identity.NewUserID()
	directory := teamfake.New(boss, member)
	if err := directory.SetRole(ctx, tenant.ID, boss, permission.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	m := platformmodule.New(platformoss.SingleTenant{Tenant: tenant}, platformoss.AdminFounders{First: tenant.ID, Teams: directory})

	if m.Edition != platform.EditionCommunity {
		t.Fatalf("edition %q", m.Edition)
	}
	for i := 0; i < 3; i++ { // any organization resolves to the one tenant
		got, err := m.Tenants.Resolve(ctx, identity.NewOrganizationID())
		if err != nil || got != tenant {
			t.Fatalf("resolve: %+v %v", got, err)
		}
	}
	if err := m.Founders.Allow(ctx, boss); err != nil {
		t.Fatalf("an administrator creates teams: %v", err)
	}
	for _, user := range []identity.UserID{member, identity.NewUserID()} {
		var refused *errx.Error
		if err := m.Founders.Allow(ctx, user); !errors.As(err, &refused) || refused.Code != "FORBIDDEN" {
			t.Fatalf("anyone else does not: %v", err)
		}
	}
	if s, err := m.Billing.Status(ctx, tenant.ID); err != nil || s.State != "none" {
		t.Fatalf("billing: %+v %v", s, err)
	}
	plan, err := m.Plans.Current(ctx, tenant.ID)
	if err != nil || plan.Limits[platform.ResourceWorkspace] != platform.Unlimited {
		t.Fatalf("plan: %+v %v", plan, err)
	}
	if err := m.Plans.Allow(ctx, tenant.ID, platform.ResourceWorkspace, 1_000_000); err != nil {
		t.Fatalf("community has no quotas: %v", err)
	}
	if p, err := m.Signup.Policy(ctx); err != nil || p.Open || p.Mode != "invitation" {
		t.Fatalf("signup policy: %+v %v", p, err)
	}
	err = m.Signup.Register(ctx, platform.SignupRequest{Email: "a@b.c"})
	var ex *errx.Error
	if !errors.As(err, &ex) || ex.Type != errx.TypeBusiness {
		t.Fatalf("signup must be refused with a business error, got %v", err)
	}
}
