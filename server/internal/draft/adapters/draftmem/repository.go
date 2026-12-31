// Package draftmem is the in-memory adapter of draft.Repository, for tests.
package draftmem

import (
	"cmp"
	"context"
	"slices"
	"sync"

	"github.com/ahoy-network/ahoy/server/internal/draft"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
)

// Repository keeps drafts in memory.
type Repository struct {
	mu     sync.Mutex
	drafts []draft.Draft
}

var _ draft.Repository = (*Repository)(nil)

// New returns an empty Repository.
func New() *Repository { return &Repository{} }

// Lock implements draft.Repository, without holding anything.
func (r *Repository) Lock(context.Context, identity.TenantID, identity.UserID) error { return nil }

// Add implements draft.Repository.
func (r *Repository) Add(_ context.Context, d draft.Draft) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.drafts = append(r.drafts, d)
	return nil
}

func (r *Repository) index(tenant identity.TenantID, owner identity.UserID, id identity.DraftID) (int, error) {
	i := slices.IndexFunc(r.drafts, func(d draft.Draft) bool { return d.Tenant == tenant && d.Owner == owner && d.ID == id })
	if i < 0 {
		return i, errx.NotFound("draft not found")
	}
	return i, nil
}

// Update implements draft.Repository.
func (r *Repository) Update(_ context.Context, d draft.Draft) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i, err := r.index(d.Tenant, d.Owner, d.ID)
	if err == nil {
		r.drafts[i] = d
	}
	return err
}

// Find implements draft.Repository.
func (r *Repository) Find(_ context.Context, tenant identity.TenantID, owner identity.UserID, id identity.DraftID) (draft.Draft, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i, err := r.index(tenant, owner, id)
	if err != nil {
		return draft.Draft{}, err
	}
	return r.drafts[i], nil
}

// List implements draft.Repository.
func (r *Repository) List(_ context.Context, tenant identity.TenantID, f draft.Filter, page query.Pagination) (query.Paginated[draft.Draft], error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	page = page.Normalize()
	found := []draft.Draft{}
	for _, d := range r.drafts {
		if d.Tenant == tenant && (f.Owner.IsZero() || d.Owner == f.Owner) && (f.Workspace.IsZero() || d.Workspace == f.Workspace) &&
			(f.Message.IsZero() || d.Message == f.Message) && (f.Rooms == nil || slices.Contains(f.Rooms, d.Room)) &&
			(f.Drafts == nil || slices.Contains(f.Drafts, d.ID)) && (len(f.States) == 0 || slices.Contains(f.States, d.State)) &&
			(f.Origin == "" || d.Origin == f.Origin) && (f.Key == "" || d.ClientKey == f.Key) && (!f.Unheard || d.DeliveredAt == nil) && (!f.Untold || d.Tell != draft.TellNothing) {
			found = append(found, d)
		}
	}
	slices.SortFunc(found, func(a, b draft.Draft) int {
		return cmp.Or(b.CreatedAt.Compare(a.CreatedAt), cmp.Compare(a.ID.String(), b.ID.String()))
	})
	out := query.Paginated[draft.Draft]{Page: query.Page{Total: len(found), Limit: page.Limit, Offset: page.Offset}}
	found = found[min(page.Offset, len(found)):]
	out.Items = found[:min(page.Limit, len(found))]
	return out, nil
}
