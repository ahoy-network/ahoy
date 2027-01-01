// Package agentsessionmem is an in-memory agentsession.Repository for unit
// tests. The shared contract test keeps it aligned with the Postgres adapter.
package agentsessionmem

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/agentsession"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Repository is an in-memory agentsession.Repository.
type Repository struct {
	mu   sync.Mutex
	rows []agentsession.Session
	seen map[place]time.Time
}

type place struct {
	tenant    identity.TenantID
	workspace identity.WorkspaceID
}

var _ agentsession.Store = (*Repository)(nil)

// New returns an empty repository.
func New() *Repository { return &Repository{seen: map[place]time.Time{}} }

func (r *Repository) index(tenant identity.TenantID, ref agentsession.Ref) int {
	return slices.IndexFunc(r.rows, func(x agentsession.Session) bool { return x.Tenant == tenant && x.Ref == ref })
}

// Lock implements agentsession.Repository, without holding anything.
func (r *Repository) Lock(context.Context, identity.TenantID, identity.UserID) error { return nil }

// Find implements agentsession.Finder.
func (r *Repository) Find(_ context.Context, ref agentsession.Ref) (agentsession.Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.rows {
		if x.Ref == ref {
			return x, nil
		}
	}
	return agentsession.Session{}, errx.NotFound("this session is in no workspace")
}

// FindByCredential implements agentsession.Finder.
func (r *Repository) FindByCredential(_ context.Context, c agentsession.Credential) ([]agentsession.Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []agentsession.Session{}
	for _, x := range r.rows {
		if x.Credential == c {
			out = append(out, x)
		}
	}
	return out, nil
}

// List implements agentsession.Repository.
func (r *Repository) List(_ context.Context, tenant identity.TenantID, owner identity.UserID) ([]agentsession.Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []agentsession.Session{}
	for _, x := range r.rows {
		if x.Tenant == tenant && x.Owner == owner {
			out = append(out, x)
		}
	}
	slices.SortFunc(out, func(a, b agentsession.Session) int {
		if c := b.AttachedAt.Compare(a.AttachedAt); c != 0 {
			return c
		}
		return cmp.Or(strings.Compare(a.Workspace.String(), b.Workspace.String()), cmp.Compare(a.Place, b.Place))
	})
	return out, nil
}

// FindMany implements agentsession.Repository.
func (r *Repository) FindMany(_ context.Context, tenant identity.TenantID, workspaces []identity.WorkspaceID) ([]agentsession.Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []agentsession.Session{}
	for _, x := range r.rows {
		if x.Tenant == tenant && slices.Contains(workspaces, x.Workspace) {
			out = append(out, x)
		}
	}
	return out, nil
}

// Add implements agentsession.Repository.
func (r *Repository) Add(_ context.Context, s agentsession.Session) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.rows {
		if x.Tenant == s.Tenant && x.Workspace == s.Workspace && x.Place == s.Place || x.Ref == s.Ref {
			return errx.Conflict("the workspace or the session is taken")
		}
	}
	r.rows = append(r.rows, s)
	return nil
}

// Remove implements agentsession.Repository.
func (r *Repository) Remove(_ context.Context, s agentsession.Session) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i := r.index(s.Tenant, s.Ref); i >= 0 {
		if at := (place{s.Tenant, r.rows[i].Workspace}); s.LastSeen().After(r.seen[at]) {
			r.seen[at] = s.LastSeen()
		}
		r.rows = slices.Delete(r.rows, i, i+1)
	}
	return nil
}

// LastSeen implements agentsession.Repository.
func (r *Repository) LastSeen(_ context.Context, tenant identity.TenantID, workspaces []identity.WorkspaceID) (map[identity.WorkspaceID]time.Time, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[identity.WorkspaceID]time.Time{}
	for _, w := range workspaces {
		if at, ok := r.seen[place{tenant, w}]; ok {
			out[w] = at
		}
	}
	return out, nil
}

// Renew implements agentsession.Repository.
func (r *Repository) Renew(_ context.Context, tenant identity.TenantID, ref agentsession.Ref, until time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i := r.index(tenant, ref); i >= 0 && r.rows[i].ExpiresAt.Before(until) {
		r.rows[i].ExpiresAt = until
	}
	return nil
}

// SetTold implements agentsession.Repository.
func (r *Repository) SetTold(_ context.Context, tenant identity.TenantID, ref agentsession.Ref, told agentsession.Told) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i := r.index(tenant, ref); i >= 0 {
		r.rows[i].State, r.rows[i].Steers = told.State, told.Steers
	}
	return nil
}
