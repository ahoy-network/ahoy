// Package inboxmem is the in-memory adapter of inbox.Repository, for tests.
package inboxmem

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"sync"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/inbox"
	"github.com/ahoy-network/ahoy/server/internal/query"
)

// Repository keeps items in memory.
type Repository struct {
	mu     sync.Mutex
	items  []inbox.Item
	places map[talk]int
}

// talk is a conversation of an agent.
type talk struct {
	tenant identity.TenantID
	agent  identity.WorkspaceID
	room   identity.RoomID
	thread identity.MessageID
}

func talkOf(x inbox.Item) talk { return talk{x.Tenant, x.Workspace, x.Room, x.Thread} }

var _ inbox.Repository = (*Repository)(nil)

// New returns an empty Repository.
func New() *Repository { return &Repository{places: map[talk]int{}} }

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
			(f.Items == nil || slices.Contains(f.Items, x.ID)) && (!f.Waking || x.Waking()) &&
			(f.Place == 0 || r.places[talkOf(x)] == f.Place) {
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

// LockAgent implements inbox.Repository, without holding anything.
func (r *Repository) LockAgent(context.Context, identity.TenantID, identity.WorkspaceID) error {
	return nil
}

// Open implements inbox.Repository.
func (r *Repository) Open(_ context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID, rooms []identity.RoomID) ([]inbox.Conversation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	open := map[talk]inbox.Conversation{}
	for _, x := range r.items {
		if x.Tenant != tenant || x.Owner != owner || x.Workspace != workspace || !slices.Contains(rooms, x.Room) || x.State != inbox.StatePending || x.Hold != inbox.HoldNone {
			continue
		}
		t := talkOf(x)
		if c, known := open[t]; !known || x.UpdatedAt.Before(c.Since) {
			open[t] = inbox.Conversation{Room: x.Room, Thread: x.Thread, Place: r.places[t], Since: x.UpdatedAt}
		}
	}
	return slices.SortedFunc(maps.Values(open), func(a, b inbox.Conversation) int {
		return cmp.Or(a.Since.Compare(b.Since), cmp.Compare(a.Room.String(), b.Room.String()), cmp.Compare(a.Thread.String(), b.Thread.String()))
	}), nil
}

// Take implements inbox.Repository.
func (r *Repository) Take(_ context.Context, tenant identity.TenantID, workspace identity.WorkspaceID, c inbox.Conversation) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	t := talk{tenant, workspace, c.Room, c.Thread}
	r.places[t] = c.Place
	for i, x := range r.items {
		if talkOf(x) == t && x.State == inbox.StatePending {
			r.items[i].DeliveredAt = nil
		}
	}
	return nil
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
	r.mu.Lock()
	maps.DeleteFunc(r.places, func(t talk, _ int) bool { return t.tenant == tenant && t.room == room && t.agent == workspace })
	r.mu.Unlock()
	return r.remove(func(x inbox.Item) bool { return x.Tenant == tenant && x.Room == room && x.Workspace == workspace }), nil
}
