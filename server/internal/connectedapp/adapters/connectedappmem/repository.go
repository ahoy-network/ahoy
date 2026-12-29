// Package connectedappmem is the in-memory adapter of connectedapp.Repository.
package connectedappmem

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/connectedapp"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Repository keeps apps in memory.
type Repository struct {
	mu   sync.Mutex
	rows []connectedapp.App
}

var _ connectedapp.Repository = (*Repository)(nil)

// New returns an empty Repository.
func New() *Repository { return &Repository{} }

func (r *Repository) find(which func(connectedapp.App) bool) (int, error) {
	if i := slices.IndexFunc(r.rows, which); i >= 0 {
		return i, nil
	}
	return -1, errx.NotFound("connected app not found")
}

// Create implements connectedapp.Repository.
func (r *Repository) Create(_ context.Context, a connectedapp.App) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if slices.ContainsFunc(r.rows, func(x connectedapp.App) bool {
		return x.Tenant == a.Tenant && x.User == a.User && x.Client == a.Client
	}) {
		return false, nil
	}
	r.rows = append(r.rows, a)
	return true, nil
}

// Lock implements connectedapp.Repository. Memory has no transactions, so it
// holds nothing.
func (r *Repository) Lock(_ context.Context, tenant identity.TenantID, user identity.UserID, id identity.ConnectedAppID) (connectedapp.App, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i, err := r.find(func(x connectedapp.App) bool { return x.Tenant == tenant && x.User == user && x.ID == id })
	if err != nil {
		return connectedapp.App{}, err
	}
	return r.rows[i], nil
}

// Find implements connectedapp.Repository.
func (r *Repository) Find(_ context.Context, tenant identity.TenantID, user identity.UserID, client string) (connectedapp.App, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i, err := r.find(func(x connectedapp.App) bool { return x.Tenant == tenant && x.User == user && x.Client == client })
	if err != nil {
		return connectedapp.App{}, err
	}
	return r.rows[i], nil
}

// Update implements connectedapp.Repository.
func (r *Repository) Update(_ context.Context, a connectedapp.App) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i, err := r.find(func(x connectedapp.App) bool { return x.Tenant == a.Tenant && x.User == a.User && x.ID == a.ID })
	if err != nil {
		return err
	}
	r.rows[i].ConnectedAt, r.rows[i].LastUsedAt, r.rows[i].DisconnectedAt, r.rows[i].SignInAfter = a.ConnectedAt, a.LastUsedAt, a.DisconnectedAt, a.SignInAfter
	return nil
}

// MarkUsed implements connectedapp.Repository.
func (r *Repository) MarkUsed(_ context.Context, tenant identity.TenantID, id identity.ConnectedAppID, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, x := range r.rows {
		if x.Tenant == tenant && x.ID == id && x.LastUsedAt.Before(at) {
			r.rows[i].LastUsedAt = at
		}
	}
	return nil
}

// List implements connectedapp.Repository.
func (r *Repository) List(_ context.Context, tenant identity.TenantID, user identity.UserID) ([]connectedapp.App, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []connectedapp.App{}
	for _, x := range r.rows {
		if x.Tenant == tenant && x.User == user && x.Connected() {
			out = append(out, x)
		}
	}
	slices.SortFunc(out, func(a, b connectedapp.App) int {
		if c := b.ConnectedAt.Compare(a.ConnectedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID.String(), b.ID.String())
	})
	return out, nil
}
