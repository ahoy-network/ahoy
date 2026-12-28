// Package picturemem is an in-memory picture.Repository for unit tests. The
// shared contract suite keeps it aligned with the Postgres adapter.
package picturemem

import (
	"cmp"
	"context"
	"slices"
	"sync"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/picture"
)

type key struct {
	tenant  identity.TenantID
	subject picture.Subject
}

// Repository is an in-memory picture.Repository.
type Repository struct {
	mu   sync.Mutex
	rows map[key]picture.Picture
}

var _ picture.Repository = (*Repository)(nil)

// New returns an empty repository.
func New() *Repository { return &Repository{rows: map[key]picture.Picture{}} }

// Save implements picture.Repository.
func (r *Repository) Save(_ context.Context, p picture.Picture) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rows[key{p.Tenant, p.Subject}] = p
	return nil
}

// Delete implements picture.Repository.
func (r *Repository) Delete(_ context.Context, tenant identity.TenantID, subject picture.Subject) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, had := r.rows[key{tenant, subject}]
	delete(r.rows, key{tenant, subject})
	return had, nil
}

// Find implements picture.Repository.
func (r *Repository) Find(_ context.Context, tenant identity.TenantID, subject picture.Subject) (picture.Picture, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p, ok := r.rows[key{tenant, subject}]; ok {
		return p, nil
	}
	return picture.Picture{}, picture.NotFound()
}

// List implements picture.Repository.
func (r *Repository) List(_ context.Context, tenant identity.TenantID) ([]picture.Info, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []picture.Info{}
	for k, p := range r.rows {
		if k.tenant == tenant {
			out = append(out, p.Info)
		}
	}
	slices.SortFunc(out, func(a, b picture.Info) int {
		return cmp.Or(cmp.Compare(a.Subject.Kind, b.Subject.Kind), cmp.Compare(a.Subject.ID(tenant), b.Subject.ID(tenant)))
	})
	return out, nil
}
