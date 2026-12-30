// Package machinemem is an in-memory machine.Repository for unit tests. The
// shared contract test keeps it aligned with the Postgres adapter.
package machinemem

import (
	"bytes"
	"context"
	"sort"
	"sync"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/machine"
	"github.com/ahoy-network/ahoy/server/internal/query"
)

// Repository is an in-memory machine.Repository.
type Repository struct {
	mu   sync.Mutex
	rows []machine.Machine
}

var _ machine.Store = (*Repository)(nil)

// New returns an empty repository.
func New() *Repository { return &Repository{} }

func notFound() error { return errx.NotFound("machine not found") }

// Create implements machine.Repository.
func (r *Repository) Create(_ context.Context, m machine.Machine) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.rows {
		if x.Tenant == m.Tenant && bytes.Equal(x.Hash, m.Hash) {
			return errx.Conflict("this secret already exists")
		}
	}
	r.rows = append(r.rows, m)
	return nil
}

func (r *Repository) index(tenant identity.TenantID, user identity.UserID, id identity.MachineID) int {
	for i, x := range r.rows {
		if x.Tenant == tenant && x.User == user && x.ID == id {
			return i
		}
	}
	return -1
}

// Lock implements machine.Repository, without holding anything.
func (r *Repository) Lock(_ context.Context, tenant identity.TenantID, user identity.UserID, id identity.MachineID) (machine.Machine, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i := r.index(tenant, user, id); i >= 0 {
		return r.rows[i], nil
	}
	return machine.Machine{}, notFound()
}

// Update implements machine.Repository.
func (r *Repository) Update(_ context.Context, m machine.Machine) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.index(m.Tenant, m.User, m.ID)
	if i < 0 {
		return notFound()
	}
	r.rows[i].RevokedAt, r.rows[i].Only = m.RevokedAt, m.Only
	return nil
}

// FindByHash implements machine.Repository.
func (r *Repository) FindByHash(_ context.Context, tenant identity.TenantID, hash []byte) (machine.Machine, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.rows {
		if x.Tenant == tenant && bytes.Equal(x.Hash, hash) {
			return x, nil
		}
	}
	return machine.Machine{}, notFound()
}

// MarkUsed implements machine.Repository.
func (r *Repository) MarkUsed(_ context.Context, tenant identity.TenantID, id identity.MachineID, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, x := range r.rows {
		if x.Tenant == tenant && x.ID == id && (x.LastUsedAt == nil || x.LastUsedAt.Before(at)) {
			r.rows[i].LastUsedAt = &at
		}
	}
	return nil
}

// FindByUser implements machine.Finder.
func (r *Repository) FindByUser(_ context.Context, user identity.UserID, id identity.MachineID) (machine.Machine, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.rows {
		if x.User == user && x.ID == id {
			return x, nil
		}
	}
	return machine.Machine{}, notFound()
}

// ListByUser implements machine.Finder.
func (r *Repository) ListByUser(_ context.Context, user identity.UserID, former bool, page query.Pagination) (query.Paginated[machine.Machine], error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	page = page.Normalize()
	var match []machine.Machine
	for _, x := range r.rows {
		if x.User == user && (former || !x.Revoked()) {
			match = append(match, x)
		}
	}
	sort.SliceStable(match, func(i, j int) bool {
		if !match[i].CreatedAt.Equal(match[j].CreatedAt) {
			return match[i].CreatedAt.After(match[j].CreatedAt)
		}
		return match[i].ID.String() < match[j].ID.String()
	})
	out := query.Paginated[machine.Machine]{Items: []machine.Machine{}, Page: query.Page{Total: len(match), Limit: page.Limit, Offset: page.Offset}}
	if page.Offset < len(match) {
		out.Items = append(out.Items, match[page.Offset:min(page.Offset+page.Limit, len(match))]...)
	}
	return out, nil
}
