// Package botruntest has the contract every botrun.Repository keeps.
package botruntest

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/botrun"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Bots are the workspaces a repository needs to exist, and their tenants.
type Bots map[identity.WorkspaceID]identity.TenantID

// RunRepositoryContract runs the suite. open returns an empty repository.
func RunRepositoryContract(t *testing.T, open func(t *testing.T, bots Bots) botrun.Repository) {
	t.Helper()
	ctx := context.Background()
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	ok := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	same := func(t *testing.T, what string, got, want any) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got %+v\nwant %+v", what, got, want)
		}
	}

	t.Run("a run", func(t *testing.T) {
		tenant, other, bot, its := identity.NewTenantID(), identity.NewTenantID(), identity.NewWorkspaceID(), identity.NewWorkspaceID()
		repo := open(t, Bots{bot: tenant, its: other})
		off, err := repo.Lock(ctx, tenant, bot)
		ok(t, err)
		same(t, "one never turned on", off, botrun.Run{Tenant: tenant, Workspace: bot})

		r := botrun.Run{Tenant: tenant, Workspace: bot, On: true, Restarts: 2, Wipes: 1, UpdatedAt: at, HandedOverAt: at}
		ok(t, repo.Update(ctx, r))
		got, err := repo.Find(ctx, tenant, bot)
		ok(t, err)
		same(t, "before a report", got, r)
		r.Keys = []identity.WorkspaceKeyID{identity.NewWorkspaceKeyID(), {}, identity.NewWorkspaceKeyID()}
		r.Report = botrun.Report{State: botrun.StateFailed, Detail: "no", Serving: true, Up: 2, Revision: 7, Restarts: 1, Wipes: 1, At: at}
		ok(t, repo.Update(ctx, r))
		got, err = repo.Lock(ctx, tenant, bot)
		ok(t, err)
		same(t, "after it", got, r)
		got, err = repo.Find(ctx, other, bot)
		ok(t, err)
		same(t, "of another tenant", got, botrun.Run{Tenant: other, Workspace: bot})

		ok(t, repo.Update(ctx, botrun.Run{Tenant: other, Workspace: its, UpdatedAt: at}))
		all, err := repo.List(ctx, tenant)
		ok(t, err)
		same(t, "listed", all, []botrun.Run{r})
		ok(t, repo.Delete(ctx, other, bot))
		all, err = repo.List(ctx, tenant)
		ok(t, err)
		same(t, "another tenant deletes nothing", len(all), 1)
		ok(t, repo.Delete(ctx, tenant, bot))
		all, err = repo.List(ctx, tenant)
		ok(t, err)
		same(t, "deleted", len(all), 0)
	})

	t.Run("a runner", func(t *testing.T) {
		tenant, other := identity.NewTenantID(), identity.NewTenantID()
		repo := open(t, nil)
		none, err := repo.Runner(ctx, tenant)
		ok(t, err)
		same(t, "none", none, botrun.Runner{})
		first := botrun.Runner{ID: identity.NewBotRunnerID(), Tenant: tenant, By: identity.NewUserID(), Name: "One", Hint: "abcd", Hash: []byte("a"), CreatedAt: at}
		ok(t, repo.SetRunner(ctx, first))
		machine := botrun.Machine{Version: "1", MemoryMB: 2048, CPUs: 4}
		ok(t, repo.Seen(ctx, tenant, first.ID, machine, at))
		first.SeenAt, first.Machine = &at, machine
		got, err := repo.Runner(ctx, tenant)
		ok(t, err)
		same(t, "seen", got, first)

		next := botrun.Runner{ID: identity.NewBotRunnerID(), Tenant: tenant, By: first.By, Name: "Two", Hint: "efgh", Hash: []byte("b"), CreatedAt: at}
		ok(t, repo.SetRunner(ctx, next))
		ok(t, repo.Seen(ctx, tenant, first.ID, machine, at)) // the one before
		got, err = repo.Runner(ctx, tenant)
		ok(t, err)
		same(t, "in its place", got, next)
		ok(t, repo.DropRunner(ctx, other))
		got, err = repo.Runner(ctx, tenant)
		ok(t, err)
		same(t, "another tenant drops nothing", got, next)
		ok(t, repo.DropRunner(ctx, tenant))
		got, err = repo.Runner(ctx, tenant)
		ok(t, err)
		same(t, "dropped", got, botrun.Runner{})
	})
}
