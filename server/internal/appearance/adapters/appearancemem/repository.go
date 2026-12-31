// Package appearancemem is the in-memory twin of appearancepg, for tests.
package appearancemem

import (
	"context"
	"sync"

	"github.com/ahoy-network/ahoy/server/internal/appearance"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Repository keeps everything in memory.
type Repository struct {
	mu     sync.Mutex
	chosen map[identity.UserID]appearance.Appearance
}

var (
	_ appearance.Repository = (*Repository)(nil)
	_ appearance.Finder     = (*Repository)(nil)
)

// New returns an empty Repository.
func New() *Repository {
	return &Repository{chosen: map[identity.UserID]appearance.Appearance{}}
}

// Save implements appearance.Repository.
func (r *Repository) Save(_ context.Context, _ identity.TenantID, user identity.UserID, a appearance.Appearance) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.chosen[user] = a
	return nil
}

// Find implements appearance.Finder.
func (r *Repository) Find(_ context.Context, user identity.UserID) (appearance.Appearance, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.chosen[user], nil
}
