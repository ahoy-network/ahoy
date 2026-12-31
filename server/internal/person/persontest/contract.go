// Package persontest holds the Repository contract suite run against every
// adapter (in-memory and Postgres), so they cannot drift apart.
package persontest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/query"
)

var at = time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)

func sample(tenant identity.TenantID, handle string) person.Person {
	return person.Person{
		Tenant: tenant, User: identity.NewUserID(), Organization: identity.NewOrganizationID(), Handle: handle,
		Profile: person.Profile{Name: "Name " + handle}, Email: handle + "@acme.test", CreatedAt: at, LastSeenAt: at,
	}
}

func code(err error) errx.Type {
	var ex *errx.Error
	if errors.As(err, &ex) {
		return ex.Type
	}
	return ""
}

func create(t *testing.T, repo person.Repository, p person.Person, want bool) {
	t.Helper()
	if created, err := repo.Create(context.Background(), p); err != nil || created != want {
		t.Fatalf("create @%s: created=%v err=%v, want created=%v", p.Handle, created, err, want)
	}
}

func same(a, b person.Person) bool {
	if !a.CreatedAt.Equal(b.CreatedAt) || !a.LastSeenAt.Equal(b.LastSeenAt) {
		return false
	}
	a.CreatedAt, a.LastSeenAt, b.CreatedAt, b.LastSeenAt = time.Time{}, time.Time{}, time.Time{}, time.Time{}
	return a == b
}

// RunRepositoryContract exercises a person.Repository.
func RunRepositoryContract(t *testing.T, newRepo func(t *testing.T) person.Repository) {
	ctx := context.Background()
	tenant, other := identity.NewTenantID(), identity.NewTenantID()

	t.Run("create and find are tenant scoped", func(t *testing.T) {
		repo := newRepo(t)
		ann := sample(tenant, "ann")
		create(t, repo, ann, true)
		for name, find := range map[string]func(context.Context, identity.TenantID, identity.UserID) (person.Person, error){"find": repo.Find, "lock": repo.Lock} {
			if got, err := find(ctx, tenant, ann.User); err != nil || !same(got, ann) {
				t.Fatalf("%s: %+v %v", name, got, err)
			}
		}
		if _, err := repo.Find(ctx, other, ann.User); code(err) != errx.TypeNotFound {
			t.Fatalf("another tenant must get NotFound, got %v", err)
		}
	})

	t.Run("create reports a taken handle or a known person", func(t *testing.T) {
		repo := newRepo(t)
		ann := sample(tenant, "ann")
		create(t, repo, ann, true)
		create(t, repo, sample(tenant, "ann"), false)
		again := ann
		again.Handle = "ann-2"
		create(t, repo, again, false)
		create(t, repo, sample(other, "ann"), true) // handles are per tenant
		if got, _ := repo.Find(ctx, tenant, ann.User); got.Handle != "ann" {
			t.Fatalf("a refused create must change nothing: %+v", got)
		}
	})

	t.Run("list is by handle and paginated", func(t *testing.T) {
		repo := newRepo(t)
		for _, h := range []string{"cid", "ann-2", "ann", "bob"} {
			create(t, repo, sample(tenant, h), true)
		}
		create(t, repo, sample(other, "zoe"), true)
		page, err := repo.List(ctx, tenant, identity.Circle{Everyone: true}, query.Pagination{Limit: 3, Offset: 1})
		if err != nil {
			t.Fatal(err)
		}
		got := []string{}
		for _, p := range page.Items {
			got = append(got, p.Handle)
		}
		if page.Page.Total != 4 || len(got) != 3 || got[0] != "ann-2" || got[1] != "bob" || got[2] != "cid" {
			t.Fatalf("list: %v %+v", got, page.Page)
		}
		if empty, err := repo.List(ctx, identity.NewTenantID(), identity.Circle{Everyone: true}, query.Pagination{}); err != nil || empty.Items == nil || len(empty.Items) != 0 {
			t.Fatalf("empty list must be []: %+v %v", empty, err)
		}
	})

	t.Run("list is who is in the circle", func(t *testing.T) {
		repo := newRepo(t)
		ann, bob := sample(tenant, "ann"), sample(tenant, "bob")
		create(t, repo, ann, true)
		create(t, repo, bob, true)
		page, err := repo.List(ctx, tenant, identity.Circle{People: []identity.UserID{bob.User}}, query.Pagination{})
		if err != nil || page.Page.Total != 1 || len(page.Items) != 1 || page.Items[0].User != bob.User {
			t.Fatalf("%+v %v", page, err)
		}
		if page, err := repo.List(ctx, tenant, identity.Circle{}, query.Pagination{}); err != nil || page.Page.Total != 0 || len(page.Items) != 0 {
			t.Fatalf("the empty circle finds nobody: %+v %v", page, err)
		}
	})

	t.Run("refresh keeps the handle and ignores older sign-ins", func(t *testing.T) {
		repo := newRepo(t)
		ann := sample(tenant, "ann")
		create(t, repo, ann, true)
		next := ann
		next.Handle, next.Name, next.Email, next.LastSeenAt = "ignored", "Ann B", "b@acme.test", at.Add(time.Hour)
		if err := repo.Refresh(ctx, next); err != nil {
			t.Fatal(err)
		}
		want := next
		want.Handle = "ann"
		if got, _ := repo.Find(ctx, tenant, ann.User); !same(got, want) {
			t.Fatalf("updated: %+v", got)
		}
		if err := repo.Refresh(ctx, ann); err != nil { // an older sign-in, delivered late
			t.Fatal(err)
		}
		if got, _ := repo.Find(ctx, tenant, ann.User); !same(got, want) {
			t.Fatalf("a late event must not go back in time: %+v", got)
		}
	})

	t.Run("a profile outlives sign-ins", func(t *testing.T) {
		repo := newRepo(t)
		ann := sample(tenant, "ann")
		create(t, repo, ann, true)
		next := ann
		next.Handle, next.Email, next.NameChosen = "ignored", "ignored@acme.test", true
		next.Profile = person.Profile{Name: "Ann B", Title: "CFO", Status: "Closing", Location: "Lima", Timezone: "America/Lima", About: "Two\nlines"}
		if err := repo.UpdateProfile(ctx, next); err != nil {
			t.Fatal(err)
		}
		want := ann
		want.Profile, want.NameChosen = next.Profile, true
		if got, _ := repo.Find(ctx, tenant, ann.User); !same(got, want) {
			t.Fatalf("updated: %+v", got)
		}
		again := ann // the next sign-in, with what iamkit knows
		again.Email, again.LastSeenAt = "new@acme.test", at.Add(time.Hour)
		if err := repo.Refresh(ctx, again); err != nil {
			t.Fatal(err)
		}
		want.Email, want.LastSeenAt = again.Email, again.LastSeenAt
		if got, _ := repo.Find(ctx, tenant, ann.User); !same(got, want) {
			t.Fatalf("a chosen name must stay: %+v", got)
		}
		next.Tenant = other
		if err := repo.UpdateProfile(ctx, next); code(err) != errx.TypeNotFound {
			t.Fatalf("another tenant: want NotFound, got %v", err)
		}
	})

	t.Run("find by handle", func(t *testing.T) {
		repo := newRepo(t)
		ann, foreign := sample(tenant, "ann"), sample(other, "ann")
		create(t, repo, foreign, true)
		create(t, repo, ann, true)
		create(t, repo, sample(other, "cat"), true)
		if got, err := repo.FindByHandle(ctx, tenant, "ann"); err != nil || !same(got, ann) {
			t.Fatalf("got %+v %v", got, err)
		}
		for _, handle := range []string{"cat", "an", ""} {
			if _, err := repo.FindByHandle(ctx, tenant, handle); code(err) != errx.TypeNotFound {
				t.Errorf("%q: want NotFound, got %v", handle, err)
			}
		}
	})

	t.Run("whoever is away is known but not offered", func(t *testing.T) {
		repo := newRepo(t)
		ann := sample(tenant, "ann")
		create(t, repo, ann, true)
		create(t, repo, sample(tenant, "bob"), true)
		if err := repo.SetAway(ctx, tenant, ann.User, true); err != nil {
			t.Fatal(err)
		}
		if got, err := repo.Find(ctx, tenant, ann.User); err != nil || !got.Away {
			t.Fatalf("find: %+v %v", got, err)
		}
		if got, err := repo.FindMany(ctx, tenant, []identity.UserID{ann.User}); err != nil || len(got) != 1 {
			t.Fatalf("find many: %+v %v", got, err)
		}
		if _, err := repo.FindByHandle(ctx, tenant, "ann"); code(err) != errx.TypeNotFound {
			t.Fatalf("by handle: want NotFound, got %v", err)
		}
		if page, err := repo.List(ctx, tenant, identity.Circle{Everyone: true}, query.Pagination{}); err != nil || page.Page.Total != 1 || page.Items[0].Handle != "bob" {
			t.Fatalf("list: %+v %v", page, err)
		}
		create(t, repo, sample(tenant, "ann"), false) // the handle stays theirs
		if err := repo.SetAway(ctx, tenant, ann.User, false); err != nil {
			t.Fatal(err)
		}
		if got, err := repo.FindByHandle(ctx, tenant, "ann"); err != nil || got.Away {
			t.Fatalf("back: %+v %v", got, err)
		}
	})

	t.Run("find many", func(t *testing.T) {
		repo := newRepo(t)
		ann, bob, foreign := sample(tenant, "ann"), sample(tenant, "bob"), sample(other, "cat")
		create(t, repo, ann, true)
		create(t, repo, bob, true)
		create(t, repo, foreign, true)
		got, err := repo.FindMany(ctx, tenant, []identity.UserID{ann.User, bob.User, foreign.User, identity.NewUserID()})
		if err != nil || len(got) != 2 {
			t.Fatalf("want the two of the tenant, got %+v %v", got, err)
		}
		if got, err := repo.FindMany(ctx, tenant, nil); err != nil || len(got) != 0 {
			t.Fatalf("no ids: %+v %v", got, err)
		}
	})

	t.Run("presence is kept apart from signing in", func(t *testing.T) {
		repo := newRepo(t)
		ann := sample(tenant, "ann")
		create(t, repo, ann, true)
		ann.HereAt = at.Add(time.Hour)
		if err := repo.UpdatePresence(ctx, ann); err != nil {
			t.Fatal(err)
		}
		ann.LastSeenAt = at.Add(2 * time.Hour)
		if err := repo.Refresh(ctx, ann); err != nil {
			t.Fatal(err)
		}
		if got, _ := repo.Find(ctx, tenant, ann.User); !got.HereAt.Equal(at.Add(time.Hour)) || got.HidesPresence {
			t.Fatalf("here: %+v", got)
		}
		ann.HereAt, ann.HidesPresence = time.Time{}, true
		if err := repo.UpdatePresence(ctx, ann); err != nil {
			t.Fatal(err)
		}
		if got, _ := repo.Find(ctx, tenant, ann.User); !got.HereAt.IsZero() || !got.HidesPresence {
			t.Fatalf("hidden: %+v", got)
		}
		ann.Tenant = other
		if err := repo.UpdatePresence(ctx, ann); code(err) != errx.TypeNotFound {
			t.Fatalf("another tenant: want NotFound, got %v", err)
		}
	})

	t.Run("update handle", func(t *testing.T) {
		repo := newRepo(t)
		ann, bob := sample(tenant, "ann"), sample(tenant, "bob")
		create(t, repo, ann, true)
		create(t, repo, bob, true)
		if err := repo.UpdateHandle(ctx, tenant, ann.User, "bob"); code(err) != errx.TypeConflict {
			t.Fatalf("taken handle: want conflict, got %v", err)
		}
		if err := repo.UpdateHandle(ctx, other, ann.User, "anna"); code(err) != errx.TypeNotFound {
			t.Fatalf("another tenant: want NotFound, got %v", err)
		}
		if err := repo.UpdateHandle(ctx, tenant, ann.User, "anna"); err != nil {
			t.Fatal(err)
		}
		if got, _ := repo.Find(ctx, tenant, ann.User); got.Handle != "anna" {
			t.Fatalf("renamed: %+v", got)
		}
	})
}
