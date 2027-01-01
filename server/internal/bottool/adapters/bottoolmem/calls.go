package bottoolmem

import (
	"cmp"
	"context"
	"slices"

	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// CallsOf implements bottool.Repository.
func (r *Repository) CallsOf(_ context.Context, tenant identity.TenantID, bot identity.WorkspaceID) ([]bottool.Call, error) {
	return r.find(func(c bottool.Call) bool { return c.Tenant == tenant && c.Bot == bot }), nil
}

// CallsFor implements bottool.Repository.
func (r *Repository) CallsFor(_ context.Context, tenant identity.TenantID, owner identity.UserID) ([]bottool.Call, error) {
	return r.find(func(c bottool.Call) bool { return c.Tenant == tenant && c.Owner == owner }), nil
}

func (r *Repository) find(is func(bottool.Call) bool) []bottool.Call {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []bottool.Call{}
	for _, c := range r.calls {
		if is(c) {
			c.Arguments = slices.Clone(c.Arguments)
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b bottool.Call) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID.String(), b.ID.String()))
	})
	return out
}

// AddCall implements bottool.Repository.
func (r *Repository) AddCall(_ context.Context, c bottool.Call) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, c)
	return nil
}

// UpdateCall implements bottool.Repository.
func (r *Repository) UpdateCall(_ context.Context, c bottool.Call) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := slices.IndexFunc(r.calls, func(x bottool.Call) bool { return x.Tenant == c.Tenant && x.ID == c.ID })
	if i < 0 {
		return bottool.ErrNoCall()
	}
	r.calls[i].State, r.calls[i].Reason, r.calls[i].StartedAt = c.State, c.Reason, c.StartedAt
	return nil
}

// DeleteCall implements bottool.Repository.
func (r *Repository) DeleteCall(_ context.Context, tenant identity.TenantID, id identity.BotToolCallID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	had := len(r.calls)
	r.calls = slices.DeleteFunc(r.calls, func(c bottool.Call) bool { return c.Tenant == tenant && c.ID == id })
	if len(r.calls) == had {
		return bottool.ErrNoCall()
	}
	return nil
}
