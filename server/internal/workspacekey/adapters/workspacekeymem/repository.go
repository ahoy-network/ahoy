// Package workspacekeymem is an in-memory workspacekey.Repository for unit
// tests. The shared contract test keeps it aligned with the Postgres adapter.
package workspacekeymem

import (
	"bytes"
	"context"
	"sort"
	"sync"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey"
)

// Repository is an in-memory workspacekey.Repository.
type Repository struct {
	mu   sync.Mutex
	rows []workspacekey.Key
}

var _ workspacekey.Repository = (*Repository)(nil)

// New returns an empty repository.
func New() *Repository { return &Repository{} }

func notFound() error { return errx.NotFound("workspace key not found") }

// Create implements workspacekey.Repository.
func (r *Repository) Create(_ context.Context, k workspacekey.Key) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.rows {
		if x.Tenant == k.Tenant && bytes.Equal(x.Hash, k.Hash) {
			return errx.Conflict("this secret already exists")
		}
	}
	r.rows = append(r.rows, k)
	return nil
}

func (r *Repository) index(tenant identity.TenantID, workspace identity.WorkspaceID, id identity.WorkspaceKeyID) int {
	for i, x := range r.rows {
		if x.Tenant == tenant && x.Workspace == workspace && x.ID == id {
			return i
		}
	}
	return -1
}

// Lock implements workspacekey.Repository, without holding anything.
func (r *Repository) Lock(_ context.Context, tenant identity.TenantID, workspace identity.WorkspaceID, id identity.WorkspaceKeyID) (workspacekey.Key, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i := r.index(tenant, workspace, id); i >= 0 {
		return r.rows[i], nil
	}
	return workspacekey.Key{}, notFound()
}

// Update implements workspacekey.Repository.
func (r *Repository) Update(_ context.Context, k workspacekey.Key) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.index(k.Tenant, k.Workspace, k.ID)
	if i < 0 {
		return notFound()
	}
	r.rows[i].RevokedAt = k.RevokedAt
	return nil
}

// FindByHash implements workspacekey.Repository.
func (r *Repository) FindByHash(_ context.Context, tenant identity.TenantID, hash []byte) (workspacekey.Key, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.rows {
		if x.Tenant == tenant && bytes.Equal(x.Hash, hash) {
			return x, nil
		}
	}
	return workspacekey.Key{}, notFound()
}

// MarkUsed implements workspacekey.Repository.
func (r *Repository) MarkUsed(_ context.Context, tenant identity.TenantID, id identity.WorkspaceKeyID, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, x := range r.rows {
		if x.Tenant == tenant && x.ID == id {
			if x.LastUsedAt == nil || x.LastUsedAt.Before(at) {
				r.rows[i].LastUsedAt = &at
			}
			return nil
		}
	}
	return notFound()
}

// List implements workspacekey.Repository.
func (r *Repository) List(_ context.Context, tenant identity.TenantID, workspace identity.WorkspaceID, page query.Pagination) (query.Paginated[workspacekey.Key], error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	page = page.Normalize()
	var match []workspacekey.Key
	for _, x := range r.rows {
		if x.Tenant == tenant && x.Workspace == workspace && !x.Revoked() {
			match = append(match, x)
		}
	}
	sort.SliceStable(match, func(i, j int) bool {
		if !match[i].CreatedAt.Equal(match[j].CreatedAt) {
			return match[i].CreatedAt.After(match[j].CreatedAt)
		}
		return match[i].ID.String() < match[j].ID.String()
	})
	out := query.Paginated[workspacekey.Key]{Items: []workspacekey.Key{}, Page: query.Page{Total: len(match), Limit: page.Limit, Offset: page.Offset}}
	if page.Offset < len(match) {
		out.Items = append(out.Items, match[page.Offset:min(page.Offset+page.Limit, len(match))]...)
	}
	return out, nil
}
