// Package inboxmem is the in-memory adapter of inbox.Repository, for tests.
package inboxmem

import (
	"cmp"
	"context"
	"slices"
	"sync"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/inbox"
	"github.com/ahoy-network/ahoy/server/internal/query"
)

// Repository keeps items in memory.
type Repository struct {
	mu    sync.Mutex
	items []inbox.Item
}

var _ inbox.Repository = (*Repository)(nil)

// New returns an empty Repository.
func New() *Repository { return &Repository{} }

// Lock implements inbox.Repository, without holding anything.
func (r *Repository) Lock(context.Context, identity.TenantID, identity.RoomID) error { return nil }

// Add implements inbox.Repository.
func (r *Repository) Add(_ context.Context, i inbox.Item) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if slices.ContainsFunc(r.items, func(x inbox.Item) bool { return x.Workspace == i.Workspace && x.Message == i.Message }) {
		return false, nil
	}
	r.items = append(r.items, i)
	return true, nil
}

func (r *Repository) index(tenant identity.TenantID, owner identity.UserID, id identity.InboxItemID) int {
	return slices.IndexFunc(r.items, func(x inbox.Item) bool { return x.Tenant == tenant && x.Owner == owner && x.ID == id })
}

// Update implements inbox.Repository.
func (r *Repository) Update(_ context.Context, i inbox.Item) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	at := r.index(i.Tenant, i.Owner, i.ID)
	if at < 0 {
		return errx.NotFound("inbox item not found")
	}
	x := &r.items[at]
	x.State, x.Hold, x.DecidedBy, x.Version, x.UpdatedAt, x.DeliveredAt = i.State, i.Hold, i.DecidedBy, i.Version, i.UpdatedAt, i.DeliveredAt
	return nil
}

// Find implements inbox.Repository.
func (r *Repository) Find(_ context.Context, tenant identity.TenantID, owner identity.UserID, id identity.InboxItemID) (inbox.Item, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	at := r.index(tenant, owner, id)
	if at < 0 {
		return inbox.Item{}, errx.NotFound("inbox item not found")
	}
	return r.items[at], nil
}

// OfMessage implements inbox.Repository.
func (r *Repository) OfMessage(_ context.Context, tenant identity.TenantID, room identity.RoomID, message identity.MessageID) ([]inbox.Item, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []inbox.Item{}
	for _, x := range r.items {
		if x.Tenant == tenant && x.Room == room && x.Message == message {
			out = append(out, x)
		}
	}
	return out, nil
}

// List implements inbox.Repository.
func (r *Repository) List(_ context.Context, tenant identity.TenantID, owner identity.UserID, rooms []identity.RoomID, f inbox.Filter, page query.Pagination) (query.Paginated[inbox.Item], error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	page = page.Normalize()
	found := []inbox.Item{}
	for _, x := range r.items {
		if x.Tenant == tenant && x.Owner == owner && slices.Contains(rooms, x.Room) &&
			(f.State == "" || x.State == f.State) && (f.Workspace.IsZero() || x.Workspace == f.Workspace) &&
			(f.Items == nil || slices.Contains(f.Items, x.ID)) && (!f.Waking || x.Waking()) {
			found = append(found, x)
		}
	}
	slices.SortFunc(found, func(a, b inbox.Item) int {
		return cmp.Or(b.CreatedAt.Compare(a.CreatedAt), cmp.Compare(a.ID.String(), b.ID.String()))
	})
	from := min(page.Offset, len(found))
	return query.Paginated[inbox.Item]{
		Items: found[from:min(from+page.Limit, len(found))],
		Page:  query.Page{Limit: page.Limit, Offset: page.Offset, Total: len(found)},
	}, nil
}

func (r *Repository) remove(match func(inbox.Item) bool) []inbox.Item {
	r.mu.Lock()
	defer r.mu.Unlock()
	gone := []inbox.Item{}
	r.items = slices.DeleteFunc(r.items, func(x inbox.Item) bool {
		if match(x) {
			gone = append(gone, x)
			return true
		}
		return false
	})
	return gone
}

// DeleteMessage implements inbox.Repository.
func (r *Repository) DeleteMessage(_ context.Context, tenant identity.TenantID, room identity.RoomID, message identity.MessageID) ([]inbox.Item, error) {
	return r.remove(func(x inbox.Item) bool { return x.Tenant == tenant && x.Room == room && x.Message == message }), nil
}

// Reassign implements inbox.Repository.
func (r *Repository) Reassign(_ context.Context, tenant identity.TenantID, room identity.RoomID, workspace identity.WorkspaceID, owner identity.UserID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, x := range r.items {
		if x.Tenant == tenant && x.Room == room && x.Workspace == workspace {
			r.items[i].Owner = owner
		}
	}
	return nil
}

// DeleteAgent implements inbox.Repository.
func (r *Repository) DeleteAgent(_ context.Context, tenant identity.TenantID, room identity.RoomID, workspace identity.WorkspaceID) ([]inbox.Item, error) {
	return r.remove(func(x inbox.Item) bool { return x.Tenant == tenant && x.Room == room && x.Workspace == workspace }), nil
}
