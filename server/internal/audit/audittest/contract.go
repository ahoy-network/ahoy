// Package audittest holds the Repository contract suite run against every
// adapter (in-memory and Postgres), so they cannot drift apart.
package audittest

import (
	"context"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/audit"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
)

// RunRepositoryContract exercises an audit.Repository.
func RunRepositoryContract(t *testing.T, newRepo func(t *testing.T) audit.Repository) {
	ctx := context.Background()
	at := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
	tenant, other := identity.NewTenantID(), identity.NewTenantID()
	entry := func(tenant identity.TenantID, kind, id string, at time.Time) audit.Entry {
		return audit.Entry{ID: identity.NewEventID(), Tenant: tenant, ActorTenant: tenant, ActorUser: identity.NewUserID(),
			Action: kind + ".changed", SubjectKind: kind, SubjectID: id, Summary: "Changed", OccurredAt: at}
	}
	add := func(t *testing.T, repo audit.Repository, entries ...audit.Entry) {
		t.Helper()
		for _, e := range entries {
			if err := repo.Append(ctx, e); err != nil {
				t.Fatal(err)
			}
		}
	}

	t.Run("append is idempotent and the first write wins", func(t *testing.T) {
		repo := newRepo(t)
		e := entry(tenant, "room", "1", at)
		again := e
		again.Summary = "Rewritten"
		add(t, repo, e, again)
		page, err := repo.List(ctx, tenant, audit.Filter{}, query.Pagination{})
		if err != nil || page.Page.Total != 1 || page.Items[0].Summary != "Changed" {
			t.Fatalf("list: %+v %v", page, err)
		}
	})

	t.Run("round trips, including a system actor and an agent", func(t *testing.T) {
		repo := newRepo(t)
		agent := entry(tenant, "room", "1", at)
		agent.ActorWorkspace = identity.NewWorkspaceID()
		system := entry(tenant, "room", "1", at.Add(-time.Hour))
		system.ActorTenant, system.ActorUser = identity.TenantID{}, identity.UserID{}
		add(t, repo, agent, system)
		page, err := repo.List(ctx, tenant, audit.Filter{}, query.Pagination{})
		if err != nil || len(page.Items) != 2 {
			t.Fatalf("list: %+v %v", page, err)
		}
		for i, want := range []audit.Entry{agent, system} {
			got := page.Items[i]
			if !got.OccurredAt.Equal(want.OccurredAt) {
				t.Fatalf("time: %v", got.OccurredAt)
			}
			got.OccurredAt = want.OccurredAt
			if got != want {
				t.Fatalf("got %+v, want %+v", got, want)
			}
		}
	})

	t.Run("list is tenant scoped, filtered, newest first and paginated", func(t *testing.T) {
		repo := newRepo(t)
		first, second, third := entry(tenant, "room", "1", at), entry(tenant, "room", "1", at.Add(time.Minute)), entry(tenant, "room", "1", at.Add(2*time.Minute))
		add(t, repo, second, first, third, entry(tenant, "room", "2", at), entry(tenant, "person", "1", at), entry(other, "room", "1", at))
		filter := audit.Filter{SubjectKind: "room", SubjectID: "1"}
		page, err := repo.List(ctx, tenant, filter, query.Pagination{Limit: 2, Offset: 1})
		if err != nil || page.Page.Total != 3 || len(page.Items) != 2 || page.Items[0].ID != second.ID || page.Items[1].ID != first.ID {
			t.Fatalf("list: %+v %v", page, err)
		}
		if all, _ := repo.List(ctx, tenant, audit.Filter{}, query.Pagination{}); all.Page.Total != 5 {
			t.Fatalf("whole tenant: %+v", all.Page)
		}
	})
}
