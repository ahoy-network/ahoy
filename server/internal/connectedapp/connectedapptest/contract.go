// Package connectedapptest is the contract every connectedapp.Repository keeps.
package connectedapptest

import (
	"context"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/connectedapp"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

var t0 = time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)

// RunRepositoryContract runs the contract against empty repositories.
func RunRepositoryContract(t *testing.T, newRepo func(t *testing.T) connectedapp.Repository) {
	ctx := context.Background()
	tenant, foreign := identity.NewTenantID(), identity.NewTenantID()
	ann, bob := identity.NewUserID(), identity.NewUserID()
	add := func(t *testing.T, r connectedapp.Repository, in identity.TenantID, who identity.UserID, client string, at time.Time) connectedapp.App {
		t.Helper()
		a := connectedapp.App{ID: identity.NewConnectedAppID(), Tenant: in, User: who, Client: client, Name: client, ConnectedAt: at, LastUsedAt: at}
		if created, err := r.Create(ctx, a); err != nil || !created {
			t.Fatalf("create: %v %v", created, err)
		}
		return a
	}
	missing := func(t *testing.T, err error) {
		t.Helper()
		var e *errx.Error
		if !errx.As(err, &e) || e.Type != errx.TypeNotFound {
			t.Fatalf("want NotFound, got %v", err)
		}
	}

	t.Run("a person has each app once", func(t *testing.T) {
		r := newRepo(t)
		a := add(t, r, tenant, ann, "claude", t0)
		again := a
		again.ID = identity.NewConnectedAppID()
		if created, err := r.Create(ctx, again); err != nil || created {
			t.Fatalf("created twice: %v %v", created, err)
		}
		add(t, r, tenant, bob, "claude", t0)
		add(t, r, foreign, ann, "claude", t0)
		got, err := r.Find(ctx, tenant, ann, "claude")
		if err != nil || got.ID != a.ID || !got.ConnectedAt.Equal(t0) || !got.Connected() || got.Name != "claude" {
			t.Fatalf("found %+v %v", got, err)
		}
		_, err = r.Find(ctx, tenant, ann, "chatgpt")
		missing(t, err)
	})

	t.Run("nobody else reaches it", func(t *testing.T) {
		r := newRepo(t)
		a := add(t, r, tenant, ann, "claude", t0)
		_, err := r.Lock(ctx, tenant, bob, a.ID)
		missing(t, err)
		_, err = r.Lock(ctx, foreign, ann, a.ID)
		missing(t, err)
		other := a
		other.User = bob
		missing(t, r.Update(ctx, other))
	})

	t.Run("lists the connected ones, the latest first", func(t *testing.T) {
		r := newRepo(t)
		older, newer, gone := add(t, r, tenant, ann, "a", t0), add(t, r, tenant, ann, "b", t0.Add(time.Hour)), add(t, r, tenant, ann, "c", t0)
		add(t, r, tenant, bob, "a", t0)
		at := t0.Add(2 * time.Hour)
		gone = gone.Disconnect(at)
		if err := r.Update(ctx, gone); err != nil {
			t.Fatal(err)
		}
		list, err := r.List(ctx, tenant, ann)
		if err != nil || len(list) != 2 || list[0].ID != newer.ID || list[1].ID != older.ID {
			t.Fatalf("listed %+v %v", list, err)
		}
		kept, err := r.Lock(ctx, tenant, ann, gone.ID)
		if err != nil || kept.Connected() || !kept.DisconnectedAt.Equal(at) || kept.SignInAfter == nil || !kept.SignInAfter.Equal(*gone.SignInAfter) {
			t.Fatalf("kept %+v %v", kept, err)
		}
		if list, err = r.List(ctx, foreign, ann); err != nil || list == nil || len(list) != 0 {
			t.Fatalf("an empty list: %#v %v", list, err)
		}
	})

	t.Run("notes the last use and never an earlier one", func(t *testing.T) {
		r := newRepo(t)
		a := add(t, r, tenant, ann, "claude", t0)
		for _, at := range []time.Time{t0.Add(time.Hour), t0.Add(time.Minute)} {
			if err := r.MarkUsed(ctx, tenant, a.ID, at); err != nil {
				t.Fatal(err)
			}
		}
		if err := r.MarkUsed(ctx, foreign, a.ID, t0.Add(9*time.Hour)); err != nil {
			t.Fatal(err)
		}
		if got, err := r.Find(ctx, tenant, ann, "claude"); err != nil || !got.LastUsedAt.Equal(t0.Add(time.Hour)) {
			t.Fatalf("last used %v %v", got.LastUsedAt, err)
		}
	})
}
