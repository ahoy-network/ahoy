// Package panelmem is an in-memory panel.Repository for unit tests. The shared
// contract suite keeps it aligned with the Postgres adapter.
package panelmem

import (
	"cmp"
	"context"
	"slices"
	"sync"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/panel"
)

// Repository is an in-memory panel.Repository.
type Repository struct {
	mu  sync.Mutex
	all []panel.Panel
}

var _ panel.Repository = (*Repository)(nil)

// New returns an empty repository.
func New() *Repository { return &Repository{} }

// Save implements panel.Repository.
func (r *Repository) Save(_ context.Context, p panel.Panel) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := slices.IndexFunc(r.all, func(x panel.Panel) bool { return x.Ref == p.Ref })
	if i < 0 {
		r.all = append(r.all, p)
		return true, nil
	}
	was := r.all[i]
	if was.Tenant != p.Tenant || (was.Room == p.Room && was.Shown == p.Shown && was.Guests == p.Guests) {
		return false, nil
	}
	r.all[i] = p
	return true, nil
}

// Forget implements panel.Repository.
func (r *Repository) Forget(_ context.Context, tenant identity.TenantID, source identity.NoticeSourceID, before time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.all = slices.DeleteFunc(r.all, func(p panel.Panel) bool {
		return p.Tenant == tenant && p.Source == source && p.UpdatedAt.Before(before)
	})
	return nil
}

// List implements panel.Repository.
func (r *Repository) List(_ context.Context, tenant identity.TenantID, in identity.RoomID) ([]panel.Panel, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []panel.Panel{}
	for _, p := range r.all {
		if p.Tenant == tenant && p.Room == in {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b panel.Panel) int {
		return cmp.Or(cmp.Compare(a.Source.String(), b.Source.String()), cmp.Compare(a.Page, b.Page))
	})
	return out, nil
}
