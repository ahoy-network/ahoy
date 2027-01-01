// Package bottoolmem is an in-memory bottool.Repository for unit tests. The
// shared contract suite keeps it aligned with the Postgres adapter.
package bottoolmem

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"sync"

	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Repository is an in-memory bottool.Repository.
type Repository struct {
	mu          sync.Mutex
	tools       []bottool.Tool
	connections []bottool.Connection
	calls       []bottool.Call
}

var _ bottool.Repository = (*Repository)(nil)

// New returns an empty repository.
func New() *Repository { return &Repository{} }

// Lock implements bottool.Repository.
func (r *Repository) Lock(context.Context, identity.TenantID) error { return nil }

// Tools implements bottool.Repository.
func (r *Repository) Tools(_ context.Context, tenant identity.TenantID) ([]bottool.Tool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []bottool.Tool{}
	for _, t := range r.tools {
		if t.Tenant == tenant {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b bottool.Tool) int {
		return cmp.Or(cmp.Compare(a.Title, b.Title), cmp.Compare(a.ID.String(), b.ID.String()))
	})
	return out, nil
}

// Create implements bottool.Repository.
func (r *Repository) Create(_ context.Context, t bottool.Tool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if slices.ContainsFunc(r.tools, func(x bottool.Tool) bool { return x.Tenant == t.Tenant && x.Name == t.Name }) {
		return errx.Conflict("this server already has " + t.Name)
	}
	r.tools = append(r.tools, t)
	return nil
}

// UpdateApp implements bottool.Repository.
func (r *Repository) UpdateApp(_ context.Context, tenant identity.TenantID, id identity.BotToolID, app bottool.App) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := slices.IndexFunc(r.tools, func(t bottool.Tool) bool { return t.Tenant == tenant && t.ID == id })
	if i < 0 {
		return bottool.NotFound()
	}
	r.tools[i].App = &app
	return nil
}

// Delete implements bottool.Repository.
func (r *Repository) Delete(_ context.Context, tenant identity.TenantID, id identity.BotToolID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	had := len(r.tools)
	r.tools = slices.DeleteFunc(r.tools, func(t bottool.Tool) bool { return t.Tenant == tenant && t.ID == id })
	if len(r.tools) == had {
		return bottool.NotFound()
	}
	r.connections = slices.DeleteFunc(r.connections, func(c bottool.Connection) bool { return c.Tool == id })
	r.calls = slices.DeleteFunc(r.calls, func(c bottool.Call) bool { return c.Tool == id })
	return nil
}

// Connections implements bottool.Repository.
func (r *Repository) Connections(_ context.Context, tenant identity.TenantID, bot identity.WorkspaceID) ([]bottool.Connection, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []bottool.Connection{}
	for _, c := range r.connections {
		if c.Tenant == tenant && c.Bot == bot {
			c.Values = maps.Clone(c.Values)
			out = append(out, c)
		}
	}
	return out, nil
}

// Bots implements bottool.Repository.
func (r *Repository) Bots(_ context.Context, tenant identity.TenantID) (map[identity.BotToolID][]identity.WorkspaceID, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[identity.BotToolID][]identity.WorkspaceID{}
	for _, c := range r.connections {
		if c.Tenant == tenant {
			out[c.Tool] = append(out[c.Tool], c.Bot)
		}
	}
	return out, nil
}

// Update implements bottool.Repository.
func (r *Repository) Update(_ context.Context, c bottool.Connection) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	c.Values = maps.Clone(c.Values)
	for i, x := range r.connections {
		if x.Bot == c.Bot && x.Tool == c.Tool {
			if x.Tenant == c.Tenant {
				r.connections[i] = c
			}
			return nil
		}
	}
	r.connections = append(r.connections, c)
	return nil
}

// Remove implements bottool.Repository.
func (r *Repository) Remove(_ context.Context, tenant identity.TenantID, bot identity.WorkspaceID, id identity.BotToolID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	had := len(r.connections)
	r.connections = slices.DeleteFunc(r.connections, func(c bottool.Connection) bool {
		return c.Tenant == tenant && c.Bot == bot && c.Tool == id
	})
	if len(r.connections) == had {
		return bottool.NotFound()
	}
	r.calls = slices.DeleteFunc(r.calls, func(c bottool.Call) bool { return c.Bot == bot && c.Tool == id })
	return nil
}
