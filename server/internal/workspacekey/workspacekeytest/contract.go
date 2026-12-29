// Package workspacekeytest holds the Repository contract suite run against
// every adapter (in-memory and Postgres), so they cannot drift apart.
package workspacekeytest

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey"
)

// Workspace is one the adapter must be able to hold keys of.
type Workspace struct {
	ID     identity.WorkspaceID
	Tenant identity.TenantID
	Owner  identity.UserID
}

func code(err error) errx.Type {
	var e *errx.Error
	if errx.As(err, &e) {
		return e.Type
	}
	return ""
}

// RunRepositoryContract exercises a workspacekey.Repository. newRepo must
// return an empty repository each call, able to hold keys of the workspaces it
// is given.
func RunRepositoryContract(t *testing.T, newRepo func(t *testing.T, workspaces []Workspace) workspacekey.Repository) {
	ctx := context.Background()
	tenantA, tenantB := identity.NewTenantID(), identity.NewTenantID()
	owner := identity.NewUserID()
	wsA := Workspace{ID: identity.NewWorkspaceID(), Tenant: tenantA, Owner: owner}
	wsA2 := Workspace{ID: identity.NewWorkspaceID(), Tenant: tenantA, Owner: owner}
	wsB := Workspace{ID: identity.NewWorkspaceID(), Tenant: tenantB, Owner: owner}
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	repo := func(t *testing.T) workspacekey.Repository { return newRepo(t, []Workspace{wsA, wsA2, wsB}) }
	key := func(w Workspace, name string, at time.Time) workspacekey.Key {
		secret, err := workspacekey.NewSecret(w.Tenant)
		if err != nil {
			t.Fatal(err)
		}
		return workspacekey.Key{
			ID: identity.NewWorkspaceKeyID(), Tenant: w.Tenant, Workspace: w.ID, Owner: w.Owner, Name: name,
			Hint: workspacekey.HintOf(secret), Hash: workspacekey.HashOf(secret), CreatedAt: at,
			Share: workspacekey.Share{Place: 2, Places: 3, AtOnce: 4},
		}
	}

	t.Run("create then find by hash", func(t *testing.T) {
		r := repo(t)
		k := key(wsA, "laptop", t0)
		if err := r.Create(ctx, k); err != nil {
			t.Fatal(err)
		}
		got, err := r.FindByHash(ctx, tenantA, k.Hash)
		if err != nil {
			t.Fatal(err)
		}
		if got.ID != k.ID || got.Workspace != wsA.ID || got.Owner != owner || got.Name != "laptop" || got.Hint != k.Hint || got.Share != k.Share ||
			!bytes.Equal(got.Hash, k.Hash) || !got.CreatedAt.Equal(t0) || got.LastUsedAt != nil || got.Revoked() {
			t.Fatalf("round trip mismatch: %+v", got)
		}
	})

	t.Run("a hash is found only in its tenant", func(t *testing.T) {
		r := repo(t)
		k := key(wsA, "laptop", t0)
		if err := r.Create(ctx, k); err != nil {
			t.Fatal(err)
		}
		if _, err := r.FindByHash(ctx, tenantB, k.Hash); code(err) != errx.TypeNotFound {
			t.Fatalf("other tenant: want NotFound, got %v", err)
		}
		if _, err := r.FindByHash(ctx, tenantA, []byte("nobody")); code(err) != errx.TypeNotFound {
			t.Fatalf("unknown hash: want NotFound, got %v", err)
		}
	})

	t.Run("the same secret cannot be stored twice", func(t *testing.T) {
		r := repo(t)
		k := key(wsA, "one", t0)
		if err := r.Create(ctx, k); err != nil {
			t.Fatal(err)
		}
		again := key(wsA, "two", t0)
		again.Hash = k.Hash
		if err := r.Create(ctx, again); code(err) != errx.TypeConflict {
			t.Fatalf("want Conflict, got %v", err)
		}
	})

	t.Run("lock is scoped by tenant and workspace", func(t *testing.T) {
		r := repo(t)
		k := key(wsA, "laptop", t0)
		if err := r.Create(ctx, k); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Lock(ctx, tenantA, wsA.ID, k.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Lock(ctx, tenantA, wsA2.ID, k.ID); code(err) != errx.TypeNotFound {
			t.Fatalf("other workspace: want NotFound, got %v", err)
		}
		if _, err := r.Lock(ctx, tenantB, wsA.ID, k.ID); code(err) != errx.TypeNotFound {
			t.Fatalf("other tenant: want NotFound, got %v", err)
		}
	})

	t.Run("update stores the revocation and nothing else", func(t *testing.T) {
		r := repo(t)
		k := key(wsA, "laptop", t0)
		if err := r.Create(ctx, k); err != nil {
			t.Fatal(err)
		}
		at := t0.Add(time.Hour)
		k.RevokedAt, k.Name = &at, "renamed"
		if err := r.Update(ctx, k); err != nil {
			t.Fatal(err)
		}
		got, err := r.FindByHash(ctx, tenantA, k.Hash)
		if err != nil {
			t.Fatal(err)
		}
		if !got.Revoked() || !got.RevokedAt.Equal(at) || got.Name != "laptop" {
			t.Fatalf("want revoked and not renamed, got %+v", got)
		}
		missing := key(wsA, "x", t0)
		if err := r.Update(ctx, missing); code(err) != errx.TypeNotFound {
			t.Fatalf("unknown key: want NotFound, got %v", err)
		}
	})

	t.Run("mark used keeps the latest time", func(t *testing.T) {
		r := repo(t)
		k := key(wsA, "laptop", t0)
		if err := r.Create(ctx, k); err != nil {
			t.Fatal(err)
		}
		late, early := t0.Add(2*time.Hour), t0.Add(time.Hour)
		for _, at := range []time.Time{late, early} {
			if err := r.MarkUsed(ctx, tenantA, k.ID, at); err != nil {
				t.Fatal(err)
			}
		}
		got, err := r.FindByHash(ctx, tenantA, k.Hash)
		if err != nil {
			t.Fatal(err)
		}
		if got.LastUsedAt == nil || !got.LastUsedAt.Equal(late) {
			t.Fatalf("want %v, got %v", late, got.LastUsedAt)
		}
	})

	t.Run("list is of one workspace, newest first, revoked included", func(t *testing.T) {
		r := repo(t)
		old, mid, recent := key(wsA, "old", t0), key(wsA, "mid", t0.Add(time.Hour)), key(wsA, "recent", t0.Add(2*time.Hour))
		other, foreign := key(wsA2, "other", t0), key(wsB, "foreign", t0)
		for _, k := range []workspacekey.Key{old, recent, mid, other, foreign} {
			if err := r.Create(ctx, k); err != nil {
				t.Fatal(err)
			}
		}
		at := t0.Add(3 * time.Hour)
		mid.RevokedAt = &at
		if err := r.Update(ctx, mid); err != nil {
			t.Fatal(err)
		}
		got, err := r.List(ctx, tenantA, wsA.ID, query.Pagination{Limit: 2})
		if err != nil {
			t.Fatal(err)
		}
		if got.Page.Total != 3 || len(got.Items) != 2 || got.Items[0].Name != "recent" || got.Items[1].Name != "mid" || !got.Items[1].Revoked() {
			t.Fatalf("unexpected page: %+v", got)
		}
		next, err := r.List(ctx, tenantA, wsA.ID, query.Pagination{Limit: 2, Offset: 2})
		if err != nil || len(next.Items) != 1 || next.Items[0].Name != "old" {
			t.Fatalf("unexpected second page: %+v %v", next, err)
		}
		none, err := r.List(ctx, tenantB, wsA.ID, query.Pagination{})
		if err != nil || len(none.Items) != 0 || none.Page.Total != 0 {
			t.Fatalf("other tenant must see nothing: %+v %v", none, err)
		}
	})
}
