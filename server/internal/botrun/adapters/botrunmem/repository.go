// Package botrunmem is an in-memory botrun.Repository for tests.
package botrunmem

import (
	"bytes"
	"cmp"
	"context"
	"slices"
	"sync"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/botrun"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Repository implements botrun.Repository.
type Repository struct {
	mu      sync.Mutex
	runs    map[identity.WorkspaceID]botrun.Run
	runners map[identity.BotRunnerID]botrun.Runner
}

var _ botrun.Repository = (*Repository)(nil)

// New returns an empty Repository.
func New() *Repository {
	return &Repository{runs: map[identity.WorkspaceID]botrun.Run{}, runners: map[identity.BotRunnerID]botrun.Runner{}}
}

// Lock implements botrun.Repository, without holding anything.
func (r *Repository) Lock(ctx context.Context, tenant identity.TenantID, workspace identity.WorkspaceID) (botrun.Run, error) {
	return r.Find(ctx, tenant, workspace)
}

// Find implements botrun.Repository.
func (r *Repository) Find(_ context.Context, tenant identity.TenantID, workspace identity.WorkspaceID) (botrun.Run, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if x, ok := r.runs[workspace]; ok && x.Tenant == tenant {
		return x, nil
	}
	return botrun.Run{Tenant: tenant, Workspace: workspace}, nil
}

// Update implements botrun.Repository.
func (r *Repository) Update(_ context.Context, x botrun.Run) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.runs[x.Workspace] = x
	return nil
}

// Delete implements botrun.Repository.
func (r *Repository) Delete(_ context.Context, tenant identity.TenantID, workspace identity.WorkspaceID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.runs[workspace].Tenant == tenant {
		delete(r.runs, workspace)
	}
	return nil
}

// List implements botrun.Repository.
func (r *Repository) List(_ context.Context, tenant identity.TenantID) ([]botrun.Run, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []botrun.Run{}
	for _, x := range r.runs {
		if x.Tenant == tenant {
			out = append(out, x)
		}
	}
	slices.SortFunc(out, func(a, b botrun.Run) int {
		return bytes.Compare([]byte(a.Workspace.String()), []byte(b.Workspace.String()))
	})
	return out, nil
}

// Runners implements botrun.Repository.
func (r *Repository) Runners(_ context.Context, tenant identity.TenantID) ([]botrun.Runner, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []botrun.Runner{}
	for _, x := range r.runners {
		if x.Tenant == tenant {
			out = append(out, x)
		}
	}
	slices.SortFunc(out, func(a, b botrun.Runner) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID.String(), b.ID.String()))
	})
	return out, nil
}

// LockRunners implements botrun.Repository, without holding anything.
func (r *Repository) LockRunners(ctx context.Context, tenant identity.TenantID) ([]botrun.Runner, error) {
	return r.Runners(ctx, tenant)
}

// SetRunner implements botrun.Repository.
func (r *Repository) SetRunner(_ context.Context, x botrun.Runner) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.runners[x.ID] = x
	return nil
}

// DropRunner implements botrun.Repository.
func (r *Repository) DropRunner(_ context.Context, tenant identity.TenantID, id identity.BotRunnerID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.runners[id].Tenant == tenant {
		delete(r.runners, id)
	}
	return nil
}

// Seen implements botrun.Repository.
func (r *Repository) Seen(_ context.Context, tenant identity.TenantID, id identity.BotRunnerID, m botrun.Machine, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if x, ok := r.runners[id]; ok && x.Tenant == tenant {
		x.SeenAt, x.Machine = &at, m
		r.runners[id] = x
	}
	return nil
}
