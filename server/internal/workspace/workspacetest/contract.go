// Package workspacetest holds the Repository contract suite run against every
// adapter (in-memory and Postgres), so they cannot drift apart.
package workspacetest

import (
	"context"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

func sample(tenant identity.TenantID, owner identity.UserID, handle string, at time.Time) workspace.Workspace {
	return workspace.Workspace{
		ID: identity.NewWorkspaceID(), Tenant: tenant, Owner: owner, Handle: handle, Name: "WS " + handle,
		Description: "d", Visibility: workspace.VisibilityPrivate, CreatedAt: at, UpdatedAt: at,
	}
}

func code(err error) errx.Type {
	var e *errx.Error
	if errx.As(err, &e) {
		return e.Type
	}
	return ""
}

// RunRepositoryContract exercises a workspace.Repository. newRepo must return
// an empty repository each call.
func RunRepositoryContract(t *testing.T, newRepo func(t *testing.T) workspace.Repository) {
	ctx := context.Background()
	tenantA, tenantB := identity.NewTenantID(), identity.NewTenantID()
	alice, bob := identity.NewUserID(), identity.NewUserID()
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	t.Run("create then find", func(t *testing.T) {
		r := newRepo(t)
		w := sample(tenantA, alice, "main", t0)
		if err := r.Create(ctx, w); err != nil {
			t.Fatal(err)
		}
		got, err := r.Find(ctx, tenantA, alice, w.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.ID != w.ID || got.Handle != "main" || got.Visibility != workspace.VisibilityPrivate || !got.CreatedAt.Equal(t0) {
			t.Fatalf("round trip mismatch: %+v", got)
		}
	})

	t.Run("handle is unique per owner and tenant", func(t *testing.T) {
		r := newRepo(t)
		if err := r.Create(ctx, sample(tenantA, alice, "dup", t0)); err != nil {
			t.Fatal(err)
		}
		if err := r.Create(ctx, sample(tenantA, alice, "dup", t0)); code(err) != errx.TypeConflict {
			t.Fatalf("want Conflict, got %v", err)
		}
		for _, w := range []workspace.Workspace{sample(tenantA, bob, "dup", t0), sample(tenantB, alice, "dup", t0)} {
			if err := r.Create(ctx, w); err != nil {
				t.Fatalf("same handle for another owner/tenant must be allowed: %v", err)
			}
		}
	})

	t.Run("find is scoped by tenant and owner", func(t *testing.T) {
		r := newRepo(t)
		w := sample(tenantA, alice, "mine", t0)
		if err := r.Create(ctx, w); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Find(ctx, tenantA, bob, w.ID); code(err) != errx.TypeNotFound {
			t.Fatalf("other owner: want NotFound, got %v", err)
		}
		if _, err := r.Find(ctx, tenantB, alice, w.ID); code(err) != errx.TypeNotFound {
			t.Fatalf("other tenant: want NotFound, got %v", err)
		}
		if _, err := r.Find(ctx, tenantA, alice, identity.NewWorkspaceID()); code(err) != errx.TypeNotFound {
			t.Fatalf("unknown id: want NotFound, got %v", err)
		}
	})

	t.Run("list is scoped, newest first, paginated", func(t *testing.T) {
		r := newRepo(t)
		for i, h := range []string{"a", "b", "c"} {
			if err := r.Create(ctx, sample(tenantA, alice, h, t0.Add(time.Duration(i)*time.Minute))); err != nil {
				t.Fatal(err)
			}
		}
		_ = r.Create(ctx, sample(tenantA, bob, "other-owner", t0))
		_ = r.Create(ctx, sample(tenantB, alice, "other-tenant", t0))

		page, err := r.List(ctx, tenantA, workspace.Filter{Owner: &alice}, query.Pagination{Limit: 2})
		if err != nil {
			t.Fatal(err)
		}
		if page.Page.Total != 3 || len(page.Items) != 2 || page.Items[0].Handle != "c" || page.Items[1].Handle != "b" {
			t.Fatalf("first page wrong: %+v", page)
		}
		next, err := r.List(ctx, tenantA, workspace.Filter{Owner: &alice}, query.Pagination{Limit: 2, Offset: 2})
		if err != nil {
			t.Fatal(err)
		}
		if len(next.Items) != 1 || next.Items[0].Handle != "a" {
			t.Fatalf("second page wrong: %+v", next)
		}
		all, err := r.List(ctx, tenantA, workspace.Filter{}, query.Pagination{})
		if err != nil {
			t.Fatal(err)
		}
		if all.Page.Total != 4 {
			t.Fatalf("no owner filter should list every owner of the tenant, got %d", all.Page.Total)
		}
	})

	t.Run("empty list is an empty slice", func(t *testing.T) {
		r := newRepo(t)
		page, err := r.List(ctx, tenantA, workspace.Filter{Owner: &alice}, query.Pagination{})
		if err != nil {
			t.Fatal(err)
		}
		if page.Items == nil || len(page.Items) != 0 || page.Page.Total != 0 {
			t.Fatalf("want empty non-nil items, got %+v", page)
		}
	})
}
