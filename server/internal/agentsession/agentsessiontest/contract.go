// Package agentsessiontest holds the Repository contract suite run against
// every adapter (in-memory and Postgres), so they cannot drift apart.
package agentsessiontest

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/agentsession"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Workspace is one the adapter must know before the suite uses it.
type Workspace struct {
	Tenant identity.TenantID
	Owner  identity.UserID
	ID     identity.WorkspaceID
}

func code(err error) errx.Type {
	var e *errx.Error
	if errx.As(err, &e) {
		return e.Type
	}
	return ""
}

// RunRepositoryContract exercises an agentsession.Store. newRepo must
// return an empty repository each call.
func RunRepositoryContract(t *testing.T, newRepo func(t *testing.T, workspaces []Workspace) agentsession.Store) {
	ctx := context.Background()
	tenantA, tenantB := identity.NewTenantID(), identity.NewTenantID()
	ann, bob := identity.NewUserID(), identity.NewUserID()
	backend := Workspace{Tenant: tenantA, Owner: ann, ID: identity.NewWorkspaceID()}
	laptop := Workspace{Tenant: tenantA, Owner: ann, ID: identity.NewWorkspaceID()}
	server := Workspace{Tenant: tenantA, Owner: bob, ID: identity.NewWorkspaceID()}
	abroad := Workspace{Tenant: tenantB, Owner: ann, ID: identity.NewWorkspaceID()}
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	setup := func(t *testing.T) agentsession.Store {
		return newRepo(t, []Workspace{backend, laptop, server, abroad})
	}
	onMachine := func() agentsession.Ref {
		return agentsession.Ref{ID: identity.NewAgentSessionID(), Credential: agentsession.Credential{Machine: identity.NewMachineID()}}
	}
	onKey := func() agentsession.Ref {
		return agentsession.Ref{ID: identity.NewAgentSessionID(), Credential: agentsession.Credential{Key: identity.NewWorkspaceKeyID()}}
	}
	onApp := func() agentsession.Ref {
		return agentsession.Ref{ID: identity.NewAgentSessionID(), Credential: agentsession.Credential{App: identity.NewConnectedAppID()}}
	}
	in := func(w Workspace, ref agentsession.Ref, at time.Time) agentsession.Session {
		return agentsession.Session{
			Ref: ref, Tenant: w.Tenant, Workspace: w.ID, Owner: w.Owner, Tool: "claude-code", AttachedAt: at, ExpiresAt: at.Add(time.Minute),
		}
	}
	add := func(t *testing.T, r agentsession.Store, s agentsession.Session) agentsession.Session {
		t.Helper()
		if err := r.Add(ctx, s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	same := func(t *testing.T, got, want agentsession.Session) {
		t.Helper()
		if !got.AttachedAt.Equal(want.AttachedAt) || !got.ExpiresAt.Equal(want.ExpiresAt) {
			t.Fatalf("times: got %+v, want %+v", got, want)
		}
		got.AttachedAt, got.ExpiresAt = want.AttachedAt, want.ExpiresAt
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	}

	t.Run("finds what was added, by machine, by key and by app", func(t *testing.T) {
		r := setup(t)
		for _, want := range []agentsession.Session{add(t, r, in(backend, onMachine(), t0)), add(t, r, in(laptop, onKey(), t0)), add(t, r, in(server, onApp(), t0))} {
			got, err := r.Find(ctx, want.Ref)
			if err != nil {
				t.Fatal(err)
			}
			same(t, got, want)
		}
	})

	t.Run("the id is nothing without its credential and tenant", func(t *testing.T) {
		r := setup(t)
		s := add(t, r, in(backend, onMachine(), t0))
		other := onMachine()
		other.ID = s.ID
		key := onKey()
		key.ID = s.ID
		app := onApp()
		app.ID = s.ID
		for name, ref := range map[string]agentsession.Ref{"another machine": other, "a key": key, "an app": app} {
			if _, err := r.Find(ctx, ref); code(err) != errx.TypeNotFound {
				t.Fatalf("%s found it: %v", name, err)
			}
			if err := r.Renew(ctx, tenantA, ref, t0.Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
			stranger := s
			stranger.Ref = ref
			if err := r.Remove(ctx, stranger); err != nil {
				t.Fatal(err)
			}
		}
		if err := r.Renew(ctx, tenantB, s.Ref, t0.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		got, err := r.Find(ctx, s.Ref)
		if err != nil {
			t.Fatal(err)
		}
		same(t, got, s)
	})

	t.Run("one per workspace and one workspace per session", func(t *testing.T) {
		r := setup(t)
		s := add(t, r, in(backend, onMachine(), t0))
		if err := r.Add(ctx, in(backend, onMachine(), t0)); code(err) != errx.TypeConflict {
			t.Fatalf("two sessions in a workspace: %v", err)
		}
		for name, other := range map[string]Workspace{"two workspaces": laptop, "two tenants": abroad} {
			if err := r.Add(ctx, in(other, s.Ref, t0)); code(err) != errx.TypeConflict {
				t.Fatalf("a session in %s: %v", name, err)
			}
		}
		namesake := onMachine()
		namesake.ID = s.ID
		add(t, r, in(server, namesake, t0)) // somebody else may name theirs the same
		if err := r.Remove(ctx, s); err != nil {
			t.Fatal(err)
		}
		if err := r.Remove(ctx, s); err != nil {
			t.Fatalf("removing it again: %v", err)
		}
		add(t, r, in(laptop, s.Ref, t0))
	})

	t.Run("keeps when the last one that left was alive", func(t *testing.T) {
		r := setup(t)
		all := []identity.WorkspaceID{backend.ID, laptop.ID, abroad.ID}
		late, early := in(backend, onMachine(), t0.Add(time.Hour)), in(backend, onKey(), t0)
		for _, s := range []agentsession.Session{late, early} { // the latest counts, whatever the order
			add(t, r, s)
			if err := r.Remove(ctx, s); err != nil {
				t.Fatal(err)
			}
		}
		add(t, r, in(laptop, onMachine(), t0)) // it is still there
		if err := r.Remove(ctx, in(laptop, onMachine(), t0)); err != nil {
			t.Fatal(err)
		}
		gone := add(t, r, in(abroad, onMachine(), t0))
		if err := r.Remove(ctx, gone); err != nil {
			t.Fatal(err)
		}
		got, err := r.LastSeen(ctx, tenantA, all)
		if err != nil || len(got) != 1 || !got[backend.ID].Equal(late.LastSeen()) {
			t.Fatalf("last seen: %v %v, want %v", got, err, late.LastSeen())
		}
		if got, err := r.LastSeen(ctx, tenantA, nil); err != nil || got == nil || len(got) != 0 {
			t.Fatalf("no workspaces: %v %v", got, err)
		}
	})

	t.Run("lists the owner's, the latest first", func(t *testing.T) {
		r := setup(t)
		first := add(t, r, in(backend, onMachine(), t0))
		second := add(t, r, in(laptop, onMachine(), t0.Add(time.Second)))
		add(t, r, in(server, onMachine(), t0))
		add(t, r, in(abroad, onMachine(), t0))
		got, err := r.List(ctx, tenantA, ann)
		if err != nil || len(got) != 2 {
			t.Fatalf("list: %+v %v", got, err)
		}
		same(t, got[0], second)
		same(t, got[1], first)
	})

	t.Run("finds the sessions of some workspaces, whoever owns them", func(t *testing.T) {
		r := setup(t)
		mine := add(t, r, in(backend, onMachine(), t0))
		theirs := add(t, r, in(server, onKey(), t0))
		add(t, r, in(laptop, onMachine(), t0))
		add(t, r, in(abroad, onMachine(), t0))
		got, err := r.FindMany(ctx, tenantA, []identity.WorkspaceID{backend.ID, server.ID, abroad.ID, identity.NewWorkspaceID()})
		if err != nil || len(got) != 2 {
			t.Fatalf("find many: %+v %v", got, err)
		}
		for _, x := range got {
			switch x.Workspace {
			case mine.Workspace:
				same(t, x, mine)
			case theirs.Workspace:
				same(t, x, theirs)
			default:
				t.Fatalf("unexpected %+v", x)
			}
		}
		if got, err := r.FindMany(ctx, tenantA, nil); err != nil || got == nil || len(got) != 0 {
			t.Fatalf("no workspaces: %+v %v", got, err)
		}
	})

	t.Run("finds the sessions of a credential in every tenant", func(t *testing.T) {
		r := setup(t)
		one, two := onMachine(), onMachine()
		two.Credential = one.Credential
		want := map[identity.TenantID]agentsession.Session{tenantA: add(t, r, in(backend, one, t0)), tenantB: add(t, r, in(abroad, two, t0))}
		add(t, r, in(laptop, onMachine(), t0))
		got, err := r.FindByCredential(ctx, one.Credential)
		if err != nil || len(got) != 2 {
			t.Fatalf("found %+v %v", got, err)
		}
		for _, x := range got {
			same(t, x, want[x.Tenant])
		}
		if got, err := r.FindByCredential(ctx, agentsession.Credential{Machine: identity.NewMachineID()}); err != nil || len(got) != 0 {
			t.Fatalf("an unknown credential: %+v %v", got, err)
		}
	})

	t.Run("keeps the state of one session", func(t *testing.T) {
		r := setup(t)
		told := in(backend, onMachine(), t0)
		told.State = agentsession.StateWaiting
		add(t, r, told)
		other := add(t, r, in(laptop, onMachine(), t0))
		stranger, steers := onMachine(), true
		stranger.ID = told.ID
		for _, x := range []struct {
			tenant identity.TenantID
			ref    agentsession.Ref
		}{{tenantA, stranger}, {tenantB, told.Ref}} {
			if err := r.SetTold(ctx, x.tenant, x.ref, agentsession.Told{State: agentsession.StateIdle}); err != nil {
				t.Fatal(err)
			}
		}
		got, err := r.Find(ctx, told.Ref)
		if err != nil {
			t.Fatal(err)
		}
		same(t, got, told)
		if err := r.SetTold(ctx, tenantA, told.Ref, agentsession.Told{State: agentsession.StateWorking, Steers: &steers}); err != nil {
			t.Fatal(err)
		}
		told.State, told.Steers = agentsession.StateWorking, &steers
		for _, want := range []agentsession.Session{told, other} {
			got, err := r.Find(ctx, want.Ref)
			if err != nil {
				t.Fatal(err)
			}
			same(t, got, want)
		}
	})

	t.Run("the expiry only moves forward", func(t *testing.T) {
		r := setup(t)
		s := add(t, r, in(backend, onMachine(), t0))
		later := t0.Add(time.Hour)
		for _, until := range []time.Time{later, t0} {
			if err := r.Renew(ctx, tenantA, s.Ref, until); err != nil {
				t.Fatal(err)
			}
		}
		got, err := r.Find(ctx, s.Ref)
		if err != nil || !got.ExpiresAt.Equal(later) {
			t.Fatalf("expiry: %+v %v", got, err)
		}
	})
}
