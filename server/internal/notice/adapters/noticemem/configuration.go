package noticemem

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/notice"
)

// Configuration implements notice.Repository.
func (r *Repository) Configuration(_ context.Context, tenant identity.TenantID, id identity.NoticeSourceID) (notice.Configuration, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, err := r.find(tenant, func(s notice.Source) bool { return s.ID == id }); err != nil {
		return notice.Configuration{}, nil
	}
	c := r.chosen[id]
	c.Specs, c.Chosen, c.Problems = slices.Clone(c.Specs), maps.Clone(c.Chosen), maps.Clone(c.Problems)
	return c, nil
}

// SaveConfiguration implements notice.Repository.
func (r *Repository) SaveConfiguration(_ context.Context, tenant identity.TenantID, id identity.NoticeSourceID, c notice.Configuration) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, err := r.find(tenant, func(s notice.Source) bool { return s.ID == id }); err != nil {
		return nil
	}
	c.Taken, c.SeenAt = r.chosen[id].Taken, r.chosen[id].SeenAt
	r.chosen[id] = c
	return nil
}

// SeeConfiguration implements notice.Repository.
func (r *Repository) SeeConfiguration(_ context.Context, tenant identity.TenantID, id identity.NoticeSourceID, revision int64, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, there := r.chosen[id]
	if _, err := r.find(tenant, func(s notice.Source) bool { return s.ID == id }); err != nil || !there {
		return nil
	}
	c.SeenAt = &at
	if revision == c.Revision {
		c.Taken = revision
	}
	r.chosen[id] = c
	return nil
}
