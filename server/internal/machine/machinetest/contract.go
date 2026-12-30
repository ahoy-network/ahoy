// Package machinetest holds the Repository contract suite run against every
// adapter (in-memory and Postgres), so they cannot drift apart.
package machinetest

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/machine"
	"github.com/ahoy-network/ahoy/server/internal/query"
)

func code(err error) errx.Type {
	var e *errx.Error
	if errx.As(err, &e) {
		return e.Type
	}
	return ""
}

// RunRepositoryContract exercises a machine.Store. newRepo must return an
// empty repository each call.
func RunRepositoryContract(t *testing.T, newRepo func(t *testing.T) machine.Store) {
	ctx := context.Background()
	tenantA, tenantB := identity.NewTenantID(), identity.NewTenantID()
	ann, bob := identity.NewUserID(), identity.NewUserID()
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	build := func(t *testing.T, tenant identity.TenantID, user identity.UserID, name string, at time.Time) machine.Machine {
		t.Helper()
		secret, err := machine.NewSecret(tenant)
		if err != nil {
			t.Fatal(err)
		}
		return machine.Machine{
			ID: identity.NewMachineID(), Tenant: tenant, User: user, Name: name,
			Hint: machine.HintOf(secret), Hash: machine.HashOf(secret), CreatedAt: at,
		}
	}
	stored := func(t *testing.T, r machine.Store) machine.Machine {
		t.Helper()
		m := build(t, tenantA, ann, "laptop", t0)
		if err := r.Create(ctx, m); err != nil {
			t.Fatal(err)
		}
		return m
	}

	t.Run("create then find by hash", func(t *testing.T) {
		r := newRepo(t)
		m := stored(t, r)
		got, err := r.FindByHash(ctx, tenantA, m.Hash)
		if err != nil {
			t.Fatal(err)
		}
		if got.ID != m.ID || got.Tenant != tenantA || got.User != ann || got.Name != "laptop" || got.Hint != m.Hint ||
			!bytes.Equal(got.Hash, m.Hash) || !got.CreatedAt.Equal(t0) || got.LastUsedAt != nil || got.Revoked() || !got.Only.IsZero() {
			t.Fatalf("round trip mismatch: %+v", got)
		}
	})

	t.Run("a hash is found only in its tenant", func(t *testing.T) {
		r := newRepo(t)
		m := stored(t, r)
		if _, err := r.FindByHash(ctx, tenantB, m.Hash); code(err) != errx.TypeNotFound {
			t.Fatalf("other tenant: want NotFound, got %v", err)
		}
		if _, err := r.FindByHash(ctx, tenantA, []byte("nobody")); code(err) != errx.TypeNotFound {
			t.Fatalf("unknown hash: want NotFound, got %v", err)
		}
	})

	t.Run("the same secret cannot be stored twice", func(t *testing.T) {
		r := newRepo(t)
		m := stored(t, r)
		again := build(t, tenantA, ann, "two", t0)
		again.Hash = m.Hash
		if err := r.Create(ctx, again); code(err) != errx.TypeConflict {
			t.Fatalf("want Conflict, got %v", err)
		}
	})

	t.Run("lock is scoped by tenant and person", func(t *testing.T) {
		r := newRepo(t)
		m := stored(t, r)
		if _, err := r.Lock(ctx, tenantA, ann, m.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Lock(ctx, tenantA, bob, m.ID); code(err) != errx.TypeNotFound {
			t.Fatalf("other person: want NotFound, got %v", err)
		}
		if _, err := r.Lock(ctx, tenantB, ann, m.ID); code(err) != errx.TypeNotFound {
			t.Fatalf("other tenant: want NotFound, got %v", err)
		}
	})

	t.Run("update stores the limit, and takes it away", func(t *testing.T) {
		r := newRepo(t)
		m := stored(t, r)
		for _, only := range []identity.TenantID{tenantB, {}} {
			m.Only = only
			if err := r.Update(ctx, m); err != nil {
				t.Fatal(err)
			}
			if got, err := r.FindByHash(ctx, tenantA, m.Hash); err != nil || got.Only != only {
				t.Fatalf("limited to %v, want %v: %v", got.Only, only, err)
			}
		}
	})

	t.Run("update stores the revocation and nothing else", func(t *testing.T) {
		r := newRepo(t)
		m := stored(t, r)
		at := t0.Add(time.Hour)
		m.RevokedAt, m.Name = &at, "renamed"
		if err := r.Update(ctx, m); err != nil {
			t.Fatal(err)
		}
		got, err := r.FindByHash(ctx, tenantA, m.Hash)
		if err != nil {
			t.Fatal(err)
		}
		if !got.Revoked() || !got.RevokedAt.Equal(at) || got.Name != "laptop" {
			t.Fatalf("want revoked and not renamed, got %+v", got)
		}
		if err := r.Update(ctx, build(t, tenantA, ann, "x", t0)); code(err) != errx.TypeNotFound {
			t.Fatalf("unknown machine: want NotFound, got %v", err)
		}
	})

	t.Run("mark used keeps the latest time", func(t *testing.T) {
		r := newRepo(t)
		m := stored(t, r)
		late, early := t0.Add(2*time.Hour), t0.Add(time.Hour)
		for _, at := range []time.Time{late, early} {
			if err := r.MarkUsed(ctx, tenantA, m.ID, at); err != nil {
				t.Fatal(err)
			}
		}
		got, err := r.FindByHash(ctx, tenantA, m.Hash)
		if err != nil {
			t.Fatal(err)
		}
		if got.LastUsedAt == nil || !got.LastUsedAt.Equal(late) {
			t.Fatalf("want %v, got %v", late, got.LastUsedAt)
		}
	})

	t.Run("a machine is found by whose it is, in whichever tenant", func(t *testing.T) {
		r := newRepo(t)
		m := stored(t, r)
		if got, err := r.FindByUser(ctx, ann, m.ID); err != nil || got.ID != m.ID || got.Tenant != tenantA {
			t.Fatalf("found %+v %v", got, err)
		}
		if _, err := r.FindByUser(ctx, bob, m.ID); code(err) != errx.TypeNotFound {
			t.Fatalf("other person: want NotFound, got %v", err)
		}
		if _, err := r.FindByUser(ctx, ann, identity.NewMachineID()); code(err) != errx.TypeNotFound {
			t.Fatalf("unknown machine: want NotFound, got %v", err)
		}
	})

	t.Run("list is of one person in every tenant, newest first, the revoked ones only when asked", func(t *testing.T) {
		r := newRepo(t)
		old, mid, recent := build(t, tenantA, ann, "old", t0), build(t, tenantA, ann, "mid", t0.Add(time.Hour)), build(t, tenantA, ann, "recent", t0.Add(2*time.Hour))
		for _, m := range []machine.Machine{old, recent, mid, build(t, tenantA, bob, "bob's", t0), build(t, tenantB, ann, "abroad", t0.Add(-time.Hour))} {
			if err := r.Create(ctx, m); err != nil {
				t.Fatal(err)
			}
		}
		at := t0.Add(3 * time.Hour)
		mid.RevokedAt = &at
		if err := r.Update(ctx, mid); err != nil {
			t.Fatal(err)
		}
		now, err := r.ListByUser(ctx, ann, false, query.Pagination{Limit: 2})
		if err != nil || now.Page.Total != 3 || len(now.Items) != 2 || now.Items[0].Name != "recent" || now.Items[1].Name != "old" {
			t.Fatalf("unexpected page without the revoked: %+v %v", now, err)
		}
		got, err := r.ListByUser(ctx, ann, true, query.Pagination{Limit: 2})
		if err != nil {
			t.Fatal(err)
		}
		if got.Page.Total != 4 || len(got.Items) != 2 || got.Items[0].Name != "recent" || got.Items[1].Name != "mid" || !got.Items[1].Revoked() {
			t.Fatalf("unexpected page: %+v", got)
		}
		next, err := r.ListByUser(ctx, ann, true, query.Pagination{Limit: 2, Offset: 2})
		if err != nil || len(next.Items) != 2 || next.Items[0].Name != "old" || next.Items[1].Name != "abroad" {
			t.Fatalf("unexpected second page: %+v %v", next, err)
		}
	})
}
