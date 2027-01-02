// Package botturnmem keeps the turns of bots in memory, for tests.
package botturnmem

import (
	"cmp"
	"context"
	"slices"
	"sync"

	"github.com/ahoy-network/ahoy/server/internal/botturn"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Repository implements botturn.Repository.
type Repository struct {
	mu    sync.Mutex
	turns []botturn.Turn
	asks  []botturn.Ask
}

var _ botturn.Repository = (*Repository)(nil)

// New builds the repository.
func New() *Repository { return &Repository{} }

// Lock implements botturn.Repository.
func (r *Repository) Lock(context.Context, identity.TenantID) error { return nil }

// Turns implements botturn.Repository.
func (r *Repository) Turns(_ context.Context, tenant identity.TenantID, bot identity.WorkspaceID) ([]botturn.Turn, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []botturn.Turn{}
	for _, t := range r.turns {
		if t.Tenant == tenant && t.Bot == bot {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b botturn.Turn) int { return cmp.Compare(a.Place, b.Place) })
	return out, nil
}

// SaveTurn implements botturn.Repository.
func (r *Repository) SaveTurn(_ context.Context, t botturn.Turn) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.turns = append(slices.DeleteFunc(r.turns, func(x botturn.Turn) bool {
		return x.Tenant == t.Tenant && x.Bot == t.Bot && x.Place == t.Place
	}), t)
	return nil
}

// AsksOf implements botturn.Repository.
func (r *Repository) AsksOf(_ context.Context, tenant identity.TenantID, bot identity.WorkspaceID) ([]botturn.Ask, error) {
	return r.find(func(a botturn.Ask) bool { return a.Tenant == tenant && a.Bot == bot }), nil
}

// AsksFor implements botturn.Repository.
func (r *Repository) AsksFor(_ context.Context, tenant identity.TenantID, owner identity.UserID) ([]botturn.Ask, error) {
	return r.find(func(a botturn.Ask) bool { return a.Tenant == tenant && a.Owner == owner }), nil
}

func (r *Repository) find(is func(botturn.Ask) bool) []botturn.Ask {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []botturn.Ask{}
	for _, a := range r.asks {
		if is(a) {
			out = append(out, a)
		}
	}
	slices.SortFunc(out, func(a, b botturn.Ask) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID.String(), b.ID.String()))
	})
	return out
}

// SaveAsk implements botturn.Repository.
func (r *Repository) SaveAsk(_ context.Context, a botturn.Ask) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i := slices.IndexFunc(r.asks, func(x botturn.Ask) bool { return x.Tenant == a.Tenant && x.ID == a.ID }); i >= 0 {
		r.asks[i].Answer, r.asks[i].Note = a.Answer, a.Note
		return nil
	}
	r.asks = append(r.asks, a)
	return nil
}

func (r *Repository) drop(goes func(botturn.Ask) bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asks = slices.DeleteFunc(r.asks, goes)
}

// DeleteAsk implements botturn.Repository.
func (r *Repository) DeleteAsk(_ context.Context, tenant identity.TenantID, id identity.BotAskID) error {
	r.drop(func(a botturn.Ask) bool { return a.Tenant == tenant && a.ID == id })
	return nil
}

// DeleteBot implements botturn.Repository.
func (r *Repository) DeleteBot(_ context.Context, tenant identity.TenantID, bot identity.WorkspaceID) error {
	r.drop(func(a botturn.Ask) bool { return a.Tenant == tenant && a.Bot == bot })
	r.mu.Lock()
	defer r.mu.Unlock()
	r.turns = slices.DeleteFunc(r.turns, func(t botturn.Turn) bool { return t.Tenant == tenant && t.Bot == bot })
	return nil
}

// DeleteOwner implements botturn.Repository.
func (r *Repository) DeleteOwner(_ context.Context, tenant identity.TenantID, owner identity.UserID, bot identity.WorkspaceID) error {
	r.drop(func(a botturn.Ask) bool { return a.Tenant == tenant && a.Bot == bot && a.Owner == owner })
	r.mu.Lock()
	defer r.mu.Unlock()
	r.turns = slices.DeleteFunc(r.turns, func(t botturn.Turn) bool { return t.Tenant == tenant && t.Bot == bot && t.Owner == owner })
	return nil
}

// DeleteRoom implements botturn.Repository.
func (r *Repository) DeleteRoom(_ context.Context, tenant identity.TenantID, room identity.RoomID, bot identity.WorkspaceID) error {
	r.drop(func(a botturn.Ask) bool { return a.Tenant == tenant && a.Room == room && a.Bot == bot })
	return nil
}
