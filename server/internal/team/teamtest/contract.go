// Package teamtest holds the contract every team.Store satisfies.
package teamtest

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/team"
)

var start = time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC)

func newTeam(slug string) team.Team {
	return team.Team{
		Tenant: identity.NewTenantID(), Organization: identity.NewOrganizationID(), Slug: slug, Name: slug, CreatedAt: start,
	}
}

func wantType(t *testing.T, err error, want errx.Type) {
	t.Helper()
	var ex *errx.Error
	if !errors.As(err, &ex) || ex.Type != want {
		t.Fatalf("got %v, want %s", err, want)
	}
}

func same(a, b team.Team) bool {
	return a.Tenant == b.Tenant && a.Organization == b.Organization && a.Slug == b.Slug && a.Name == b.Name && a.CreatedAt.Equal(b.CreatedAt)
}

// RunRepositoryContract runs the suite against the repository of build.
func RunRepositoryContract(t *testing.T, build func(*testing.T) team.Store) {
	ctx := context.Background()
	create := func(t *testing.T, r team.Store, slug string) team.Team {
		t.Helper()
		tm := newTeam(slug)
		if ok, err := r.Create(ctx, tm); err != nil || !ok {
			t.Fatalf("create: %v %v", ok, err)
		}
		return tm
	}

	t.Run("finds a team by each of its names", func(t *testing.T) {
		r := build(t)
		create(t, r, "other")
		want := create(t, r, "acme")
		for name, find := range map[string]func() (team.Team, error){
			"tenant":       func() (team.Team, error) { return r.Get(ctx, want.Tenant) },
			"address":      func() (team.Team, error) { return r.FindBySlug(ctx, "acme") },
			"organization": func() (team.Team, error) { return r.FindByOrganization(ctx, want.Organization) },
		} {
			if got, err := find(); err != nil || !same(got, want) {
				t.Errorf("by %s: %+v %v", name, got, err)
			}
		}
		_, err := r.Get(ctx, identity.NewTenantID())
		wantType(t, err, errx.TypeNotFound)
		_, err = r.FindBySlug(ctx, "nobody")
		wantType(t, err, errx.TypeNotFound)
		_, err = r.FindByOrganization(ctx, identity.NewOrganizationID())
		wantType(t, err, errx.TypeNotFound)
	})

	t.Run("creates nothing over another team", func(t *testing.T) {
		r := build(t)
		first := create(t, r, "acme")
		tenant, organization, slug := newTeam("a"), newTeam("b"), newTeam("acme")
		tenant.Tenant, organization.Organization = first.Tenant, first.Organization
		for _, tm := range []team.Team{tenant, organization, slug} {
			if ok, err := r.Create(ctx, tm); err != nil || ok {
				t.Errorf("%+v: %v %v", tm, ok, err)
			}
		}
	})

	t.Run("updates the organization and the name, not the address", func(t *testing.T) {
		r := build(t)
		other, tm := create(t, r, "other"), create(t, r, "acme")
		change := tm
		change.Organization, change.Name, change.Slug = identity.NewOrganizationID(), "Acme 2", "changed"
		if err := r.Update(ctx, change); err != nil {
			t.Fatal(err)
		}
		change.Slug = "acme"
		if got, err := r.Get(ctx, tm.Tenant); err != nil || !same(got, change) {
			t.Fatalf("%+v %v", got, err)
		}
		if got, err := r.Get(ctx, other.Tenant); err != nil || !same(got, other) {
			t.Fatalf("another team changed: %+v %v", got, err)
		}
		change.Organization = other.Organization
		wantType(t, r.Update(ctx, change), errx.TypeConflict)
		wantType(t, r.Update(ctx, newTeam("unknown")), errx.TypeNotFound)
	})

	t.Run("lists the teams someone is in", func(t *testing.T) {
		r := build(t)
		a, b, c := create(t, r, "a"), create(t, r, "b"), create(t, r, "c")
		ann, bob := identity.NewUserID(), identity.NewUserID()
		join := func(tm team.Team, user identity.UserID, at time.Time) {
			t.Helper()
			if joined, err := r.Join(ctx, tm.Tenant, user, at, false); err != nil || !joined {
				t.Fatalf("join: %v %v", joined, err)
			}
		}
		join(b, ann, start)
		join(a, ann, start.Add(time.Hour))
		join(c, ann, start.Add(2*time.Hour))
		join(c, bob, start)
		if err := r.Leave(ctx, c.Tenant, ann, start.Add(3*time.Hour)); err != nil {
			t.Fatal(err)
		}
		got, err := r.ListByUser(ctx, ann)
		if err != nil || len(got) != 2 || !same(got[0], b) || !same(got[1], a) {
			t.Fatalf("%+v %v", got, err)
		}
		if got, err := r.ListByUser(ctx, bob); err != nil || len(got) != 1 || !same(got[0], c) {
			t.Fatalf("someone else left too: %+v %v", got, err)
		}
	})

	t.Run("the latest of joining and leaving wins", func(t *testing.T) {
		r := build(t)
		tm, user := create(t, r, "acme"), identity.NewUserID()
		_, err := r.Member(ctx, tm.Tenant, user)
		wantType(t, err, errx.TypeNotFound)
		leave := func(ctx context.Context, tenant identity.TenantID, user identity.UserID, at time.Time) (bool, error) {
			return false, r.Leave(ctx, tenant, user, at)
		}
		join := func(ctx context.Context, tenant identity.TenantID, user identity.UserID, at time.Time) (bool, error) {
			return r.Join(ctx, tenant, user, at, false)
		}
		for _, step := range []struct {
			name   string
			do     func(context.Context, identity.TenantID, identity.UserID, time.Time) (bool, error)
			at     time.Duration
			enters bool
			joined time.Duration
			out    bool
		}{
			{"joins", join, 2 * time.Hour, true, 2 * time.Hour, false},
			{"joining again changes nothing", join, 3 * time.Hour, false, 2 * time.Hour, false},
			{"an old leave does nothing", leave, time.Hour, false, 2 * time.Hour, false},
			{"leaves", leave, 4 * time.Hour, false, 2 * time.Hour, true},
			{"an old join does nothing", join, 3 * time.Hour, false, 2 * time.Hour, true},
			{"comes back", join, 5 * time.Hour, true, 5 * time.Hour, false},
		} {
			if enters, err := step.do(ctx, tm.Tenant, user, start.Add(step.at)); err != nil || enters != step.enters {
				t.Fatalf("%s: %v %v", step.name, enters, err)
			}
			m, err := r.Member(ctx, tm.Tenant, user)
			if err != nil || m.Out() != step.out || !m.JoinedAt.Equal(start.Add(step.joined)) {
				t.Fatalf("%s: %+v %v", step.name, m, err)
			}
		}
	})

	t.Run("leaving closes the door to someone never seen", func(t *testing.T) {
		r := build(t)
		tm, user := create(t, r, "acme"), identity.NewUserID()
		if err := r.Leave(ctx, tm.Tenant, user, start.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		if joined, err := r.Join(ctx, tm.Tenant, user, start, false); err != nil || joined {
			t.Fatalf("an old join opened it: %v %v", joined, err)
		}
		if m, err := r.Member(ctx, tm.Tenant, user); err != nil || !m.Out() {
			t.Fatalf("%+v %v", m, err)
		}
	})

	t.Run("a deleted team is found nowhere and keeps its address", func(t *testing.T) {
		r := build(t)
		tm, other, user := create(t, r, "acme"), create(t, r, "other"), identity.NewUserID()
		for _, x := range []team.Team{tm, other} {
			if _, err := r.Join(ctx, x.Tenant, user, start, false); err != nil {
				t.Fatal(err)
			}
		}
		for range 2 {
			if err := r.Delete(ctx, tm.Tenant, start); err != nil {
				t.Fatal(err)
			}
		}
		if got, err := r.Lock(ctx, other.Tenant); err != nil || !same(got, other) {
			t.Fatalf("lock: %+v %v", got, err)
		}
		_, err := r.Lock(ctx, tm.Tenant)
		wantType(t, err, errx.TypeNotFound)
		_, err = r.Get(ctx, tm.Tenant)
		wantType(t, err, errx.TypeNotFound)
		_, err = r.FindBySlug(ctx, tm.Slug)
		wantType(t, err, errx.TypeNotFound)
		_, err = r.FindByOrganization(ctx, tm.Organization)
		wantType(t, err, errx.TypeNotFound)
		wantType(t, r.Update(ctx, tm), errx.TypeNotFound)
		if got, err := r.ListByUser(ctx, user); err != nil || len(got) != 1 || !same(got[0], other) {
			t.Fatalf("%+v %v", got, err)
		}
		if created, err := r.Create(ctx, newTeam("acme")); err != nil || created {
			t.Fatalf("its address was given away: %v %v", created, err)
		}
	})

	t.Run("remembers when a role changed", func(t *testing.T) {
		r := build(t)
		tm, user := create(t, r, "acme"), identity.NewUserID()
		if _, err := r.Join(ctx, tm.Tenant, user, start, false); err != nil {
			t.Fatal(err)
		}
		if m, err := r.Member(ctx, tm.Tenant, user); err != nil || m.RoleChangedAt != nil {
			t.Fatalf("%+v %v", m, err)
		}
		if err := r.MarkRole(ctx, tm.Tenant, user, start.Add(time.Hour), false); err != nil {
			t.Fatal(err)
		}
		if m, err := r.Member(ctx, tm.Tenant, user); err != nil || m.RoleChangedAt == nil || !m.RoleChangedAt.Equal(start.Add(time.Hour)) {
			t.Fatalf("%+v %v", m, err)
		}
	})

	t.Run("a role may change before they arrive", func(t *testing.T) {
		r := build(t)
		tm, user, gone := create(t, r, "acme"), identity.NewUserID(), identity.NewUserID()
		for _, u := range []identity.UserID{user, gone} {
			if err := r.MarkRole(ctx, tm.Tenant, u, start, false); err != nil {
				t.Fatal(err)
			}
		}
		check := func(u identity.UserID, joined, out bool) {
			t.Helper()
			m, err := r.Member(ctx, tm.Tenant, u)
			if err != nil || m.JoinedAt.IsZero() == joined || m.Out() != out || m.RoleChangedAt == nil {
				t.Fatalf("%+v %v", m, err)
			}
			if mine, err := r.ListByUser(ctx, u); err != nil || (len(mine) == 1) != (joined && !out) {
				t.Fatalf("%+v %v", mine, err)
			}
		}
		check(user, false, false)
		if joined, err := r.Join(ctx, tm.Tenant, user, start.Add(time.Minute), false); err != nil || !joined {
			t.Fatalf("%v %v", joined, err)
		}
		check(user, true, false)
		if err := r.Leave(ctx, tm.Tenant, gone, start.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
		check(gone, true, true)
	})

	t.Run("knows its guests", func(t *testing.T) {
		r := build(t)
		tm, elsewhere := create(t, r, "acme"), create(t, r, "labs")
		gus, eve, bob, early := identity.NewUserID(), identity.NewUserID(), identity.NewUserID(), identity.NewUserID()
		step := func(_ bool, err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		want := func(users ...identity.UserID) {
			t.Helper()
			got, err := r.Guests(ctx, tm.Tenant)
			if err != nil || !slices.Equal(got, users) {
				t.Fatalf("%v %v", got, err)
			}
		}
		step(r.Join(ctx, tm.Tenant, gus, start, true))
		step(r.Join(ctx, tm.Tenant, eve, start.Add(time.Minute), true))
		step(r.Join(ctx, tm.Tenant, bob, start, false))
		step(r.Join(ctx, elsewhere.Tenant, bob, start, true))
		step(false, r.MarkRole(ctx, tm.Tenant, early, start, true))
		want(gus, eve)
		if m, err := r.Member(ctx, tm.Tenant, gus); err != nil || !m.Guest {
			t.Fatalf("%+v %v", m, err)
		}
		step(false, r.MarkRole(ctx, tm.Tenant, gus, start.Add(time.Hour), false))
		want(eve)
		step(false, r.Leave(ctx, tm.Tenant, eve, start.Add(time.Hour)))
		want()
		step(r.Join(ctx, tm.Tenant, eve, start.Add(2*time.Hour), false))
		want()
	})

	runInvitations(t, build, create)
}
