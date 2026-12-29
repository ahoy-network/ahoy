// Package botpackmem is an in-memory botpack.Repository for unit tests. The
// shared contract suite keeps it aligned with the Postgres adapter.
package botpackmem

import (
	"context"
	"maps"
	"slices"
	"sync"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Repository is an in-memory botpack.Repository.
type Repository struct {
	mu       sync.Mutex
	packages map[identity.BotPackageID]botpack.Package
	parts    map[identity.BotPackageID][]botpack.Part
	setups   map[identity.WorkspaceID]botpack.Setup
}

var _ botpack.Store = (*Repository)(nil)

// New returns an empty repository.
func New() *Repository {
	return &Repository{
		packages: map[identity.BotPackageID]botpack.Package{}, parts: map[identity.BotPackageID][]botpack.Part{},
		setups: map[identity.WorkspaceID]botpack.Setup{},
	}
}

// Create implements botpack.Repository.
func (r *Repository) Create(_ context.Context, p botpack.Package) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.packages[p.ID] = p
	return nil
}

// Lock implements botpack.Repository, without holding anything.
func (r *Repository) Lock(_ context.Context, tenant identity.TenantID, id identity.BotPackageID) (botpack.Package, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.packages[id]
	if !ok || p.Tenant != tenant {
		return botpack.Package{}, botpack.NotFound()
	}
	return p, nil
}

// AddPart implements botpack.Repository.
func (r *Repository) AddPart(_ context.Context, _ identity.TenantID, id identity.BotPackageID, part botpack.Part) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.parts[id] = append(r.parts[id], part)
	return nil
}

// Update implements botpack.Repository.
func (r *Repository) Update(_ context.Context, p botpack.Package) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if has, ok := r.packages[p.ID]; ok && has.Tenant == p.Tenant {
		r.packages[p.ID] = p
	}
	return nil
}

// Content implements botpack.Repository.
func (r *Repository) Content(_ context.Context, tenant identity.TenantID, id identity.BotPackageID) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []byte{}
	if r.packages[id].Tenant != tenant {
		return out, nil
	}
	parts := slices.SortedFunc(slices.Values(r.parts[id]), func(a, b botpack.Part) int { return int(a.Offset - b.Offset) })
	for _, p := range parts {
		out = append(out, p.Data...)
	}
	return out, nil
}

// drop expects the caller to hold the lock. What has the package goes with it.
func (r *Repository) drop(match func(botpack.Package) bool) {
	for id, p := range r.packages {
		if !match(p) {
			continue
		}
		delete(r.packages, id)
		delete(r.parts, id)
		maps.DeleteFunc(r.setups, func(_ identity.WorkspaceID, s botpack.Setup) bool { return s.Package == id })
	}
}

// Delete implements botpack.Repository.
func (r *Repository) Delete(_ context.Context, tenant identity.TenantID, id identity.BotPackageID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.drop(func(p botpack.Package) bool { return p.Tenant == tenant && p.ID == id })
	return nil
}

// DropUnused implements botpack.Repository.
func (r *Repository) DropUnused(_ context.Context, tenant identity.TenantID, by identity.UserID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.drop(func(p botpack.Package) bool { return p.Tenant == tenant && p.By == by && p.Workspace.IsZero() })
	return nil
}

// Setup implements botpack.Repository.
func (r *Repository) Setup(_ context.Context, tenant identity.TenantID, workspace identity.WorkspaceID) (botpack.Setup, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.setups[workspace]
	if !ok || s.Tenant != tenant {
		return botpack.Setup{}, botpack.NotFound()
	}
	s.Values, s.Secrets, s.Published = maps.Clone(s.Values), maps.Clone(s.Secrets), maps.Clone(s.Published)
	return s, nil
}

// LockSetup implements botpack.Repository, without holding anything.
func (r *Repository) LockSetup(ctx context.Context, tenant identity.TenantID, workspace identity.WorkspaceID) (botpack.Setup, error) {
	return r.Setup(ctx, tenant, workspace)
}

// SaveSetup implements botpack.Repository.
func (r *Repository) SaveSetup(_ context.Context, s botpack.Setup) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	s.Values, s.Secrets, s.Published = maps.Clone(s.Values), maps.Clone(s.Secrets), maps.Clone(s.Published)
	r.setups[s.Workspace] = s
	return nil
}

// FindTenant implements botpack.Finder.
func (r *Repository) FindTenant(_ context.Context, workspace identity.WorkspaceID) (identity.TenantID, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s, ok := r.setups[workspace]; ok {
		return s.Tenant, nil
	}
	return identity.TenantID{}, botpack.NotFound()
}

// Revisions implements botpack.Repository.
func (r *Repository) Revisions(_ context.Context, tenant identity.TenantID) (map[identity.WorkspaceID]int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[identity.WorkspaceID]int64{}
	for id, s := range r.setups {
		if s.Tenant == tenant {
			out[id] = s.Revision
		}
	}
	return out, nil
}

// ForgetSetup implements botpack.Repository.
func (r *Repository) ForgetSetup(_ context.Context, tenant identity.TenantID, workspace identity.WorkspaceID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.drop(func(p botpack.Package) bool { return p.Tenant == tenant && p.Workspace == workspace })
	return nil
}
