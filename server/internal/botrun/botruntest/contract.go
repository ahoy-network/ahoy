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
		r.Runner, r.Left = identity.NewBotRunnerID(), []identity.BotRunnerID{identity.NewBotRunnerID(), identity.NewBotRunnerID()}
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

	t.Run("the runners", func(t *testing.T) {
		tenant, other := identity.NewTenantID(), identity.NewTenantID()
		repo := open(t, nil)
		are := func(what string, want ...botrun.Runner) {
			t.Helper()
			for _, read := range []func(context.Context, identity.TenantID) ([]botrun.Runner, error){repo.Runners, repo.LockRunners} {
				got, err := read(ctx, tenant)
				ok(t, err)
				same(t, what, len(got), len(want))
				for i := range want {
					same(t, what, got[i], want[i])
				}
			}
		}
		are("none")
		first := botrun.Runner{ID: identity.NewBotRunnerID(), Tenant: tenant, By: identity.NewUserID(), Name: "One", Hint: "abcd", Hash: []byte("a"), CreatedAt: at}
		next := botrun.Runner{ID: identity.NewBotRunnerID(), Tenant: tenant, By: first.By, Name: "Two", Hint: "efgh", Hash: []byte("b"), CreatedAt: at.Add(time.Second)}
		ok(t, repo.SetRunner(ctx, next))
		ok(t, repo.SetRunner(ctx, first))
		are("in the order they came", first, next)
		machine := botrun.Machine{Version: "1", MemoryMB: 2048, CPUs: 4}
		ok(t, repo.Seen(ctx, tenant, first.ID, machine, at))
		ok(t, repo.Seen(ctx, other, next.ID, machine, at))
		first.SeenAt, first.Machine = &at, machine
		are("only one seen", first, next)

		first.Name, first.Hint, first.Hash = "Uno", "ijkl", []byte("c")
		ok(t, repo.SetRunner(ctx, first))
		are("changed", first, next)
		first.SeenAt, first.Machine = nil, botrun.Machine{}
		ok(t, repo.SetRunner(ctx, first))
		are("as one that has not come", first, next)
		ok(t, repo.DropRunner(ctx, other, first.ID))
		are("another tenant drops nothing", first, next)
		ok(t, repo.DropRunner(ctx, tenant, first.ID))
		are("one dropped", next)
	})
}
