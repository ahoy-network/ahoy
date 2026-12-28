package teampg_test

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teamfake"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teampg"
	"github.com/ahoy-network/ahoy/server/internal/team/teamsvc"
	"github.com/ahoy-network/ahoy/server/internal/team/teamtest"
)

func TestPostgresRepositoryContract(t *testing.T) {
	dbtest.URL(t) // skip cleanly when AHOY_TEST_DATABASE_URL is unset
	teamtest.RunRepositoryContract(t, func(t *testing.T) team.Store { return teampg.New(dbtest.Pool(t)) })
}

// slow answers late enough for two changes to overlap.
type slow struct{ *teamfake.Directory }

func (s slow) Colleagues(ctx context.Context, tenant identity.TenantID) ([]team.Colleague, error) {
	out, err := s.Directory.Colleagues(ctx, tenant)
	time.Sleep(100 * time.Millisecond)
	return out, err
}

// Each of two owners may leave because the other stays, so one has to wait for
// the other to be gone before deciding.
func TestTwoOwnersCannotBothLeave(t *testing.T) {
	ctx, pool := t.Context(), dbtest.Pool(t)
	ann, bob, cat := identity.NewUserID(), identity.NewUserID(), identity.NewUserID()
	directory := teamfake.New(ann, bob, cat)
	directory.Give(ann, permission.RoleOwner)
	directory.Give(bob, permission.RoleOwner)
	svc := teamsvc.New(teamsvc.Deps{Store: teampg.New(pool), Directory: slow{directory}, Tx: database.NewRunner(pool), Events: &eventtest.Recorder{}})
	tm, err := svc.Ensure(ctx, team.Team{Tenant: identity.NewTenantID(), Organization: identity.NewOrganizationID(), Name: "Acme", CreatedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	var running sync.WaitGroup
	refused := make(chan error, 2)
	for _, owner := range []identity.UserID{ann, bob} {
		running.Go(func() { refused <- svc.Leave(ctx, tm.Tenant, owner, team.Leave{}) })
	}
	running.Wait()
	if one, two := <-refused, <-refused; (one == nil) == (two == nil) {
		t.Fatalf("exactly one leaves: %v / %v", one, two)
	}
	left, err := directory.Colleagues(ctx, tm.Tenant)
	if err != nil || !slices.ContainsFunc(left, func(c team.Colleague) bool { return c.Role == permission.RoleOwner }) {
		t.Fatalf("nobody owns it: %+v %v", left, err)
	}
}
