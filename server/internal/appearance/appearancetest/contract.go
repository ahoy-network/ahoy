// Package appearancetest has the contract of appearance.Repository and
// appearance.Finder.
package appearancetest

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/appearance"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Store is what an adapter implements.
type Store interface {
	appearance.Repository
	appearance.Finder
}

// RunRepositoryContract exercises a Store. newStore must return an empty one
// each call.
func RunRepositoryContract(t *testing.T, newStore func(t *testing.T) Store) {
	ann, bob := identity.NewUserID(), identity.NewUserID()
	here, there := identity.NewTenantID(), identity.NewTenantID()
	s := newStore(t)
	has := func(user identity.UserID, theme string) {
		t.Helper()
		if got, err := s.Find(t.Context(), user); err != nil || got.Theme != theme {
			t.Fatalf("theme %q, want %q: %v", got.Theme, theme, err)
		}
	}
	save := func(tenant identity.TenantID, user identity.UserID, theme string) {
		t.Helper()
		if err := s.Save(t.Context(), tenant, user, appearance.Appearance{Theme: theme}); err != nil {
			t.Fatal(err)
		}
	}

	has(ann, "")
	save(here, ann, "gruvbox")
	has(ann, "gruvbox")
	has(bob, "")
	// It is of the person: chosen in another team, it is the same one.
	save(there, ann, "nord")
	has(ann, "nord")
	save(here, bob, "gruvbox")
	save(here, ann, "")
	has(ann, "")
	has(bob, "gruvbox")
}
