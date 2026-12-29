// Package noticemem is an in-memory notice.Repository for unit tests. The
// shared contract suite keeps it aligned with the Postgres adapter.
package noticemem

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/query"
)

// Repository is an in-memory notice.Repository.
type Repository struct {
	mu      sync.Mutex
	sources []notice.Source
	used    map[identity.NoticeSourceID]int
}

var _ notice.Repository = (*Repository)(nil)

// New returns an empty repository.
func New() *Repository { return &Repository{used: map[identity.NoticeSourceID]int{}} }

func (r *Repository) find(tenant identity.TenantID, match func(notice.Source) bool) (int, error) {
	i := slices.IndexFunc(r.sources, func(s notice.Source) bool { return s.Tenant == tenant && match(s) })
	if i < 0 {
		return i, errx.NotFound("notices not found")
	}
	return i, nil
}

func (r *Repository) one(tenant identity.TenantID, match func(notice.Source) bool) (notice.Source, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i, err := r.find(tenant, match)
	if err != nil {
		return notice.Source{}, err
	}
	return r.sources[i], nil
}

// Create implements notice.Repository.
func (r *Repository) Create(_ context.Context, s notice.Source) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sources = append(r.sources, s)
	return nil
}

// Lock implements notice.Repository, without holding anything.
func (r *Repository) Lock(_ context.Context, tenant identity.TenantID, in identity.RoomID, id identity.NoticeSourceID) (notice.Source, error) {
	return r.one(tenant, func(s notice.Source) bool { return s.Room == in && s.ID == id })
}

// Delete implements notice.Repository.
func (r *Repository) Delete(_ context.Context, tenant identity.TenantID, id identity.NoticeSourceID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sources = slices.DeleteFunc(r.sources, func(s notice.Source) bool { return s.Tenant == tenant && s.ID == id })
	return nil
}

// FindByHash implements notice.Repository.
func (r *Repository) FindByHash(_ context.Context, tenant identity.TenantID, hash []byte) (notice.Source, error) {
	return r.one(tenant, func(s notice.Source) bool { return bytes.Equal(s.Hash, hash) })
}

// Use implements notice.Repository.
func (r *Repository) Use(_ context.Context, tenant identity.TenantID, id identity.NoticeSourceID, at time.Time) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i, err := r.find(tenant, func(s notice.Source) bool { return s.ID == id })
	if err != nil {
		return 0, err
	}
	if last := r.sources[i].LastUsedAt; last == nil || !last.Truncate(time.Minute).Equal(at.Truncate(time.Minute)) {
		r.used[id] = 0
	}
	r.used[id]++
	r.sources[i].LastUsedAt = &at
	return r.used[id], nil
}

// List implements notice.Repository.
func (r *Repository) List(_ context.Context, tenant identity.TenantID, in identity.RoomID, page query.Pagination) (query.Paginated[notice.Source], error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	page = page.Normalize()
	found := []notice.Source{}
	for _, s := range r.sources {
		if s.Tenant == tenant && s.Room == in {
			found = append(found, s)
		}
	}
	slices.SortFunc(found, func(a, b notice.Source) int {
		if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID.String(), b.ID.String())
	})
	out := query.Paginated[notice.Source]{Items: found[min(page.Offset, len(found)):min(page.Offset+page.Limit, len(found))]}
	out.Page.Limit, out.Page.Offset, out.Page.Total = page.Limit, page.Offset, len(found)
	return out, nil
}
