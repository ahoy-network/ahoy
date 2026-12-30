// Package noticemem is an in-memory notice.Repository for unit tests. The
// shared contract suite keeps it aligned with the Postgres adapter.
package noticemem

import (
	"bytes"
	"cmp"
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
	threads []notice.Thread
	talked  map[string]*minute
	outbox  []outbound
	links   []notice.Link
	calls   []notice.Call
	paired  map[identity.NoticeSourceID]notice.Pairing
	chosen  map[identity.NoticeSourceID]notice.Configuration
}

type minute struct {
	at time.Time
	n  int
}

type outbound struct {
	notice.Outbound
	until time.Time
}

var _ notice.Repository = (*Repository)(nil)

// New returns an empty repository.
func New() *Repository {
	return &Repository{used: map[identity.NoticeSourceID]int{}, talked: map[string]*minute{}, paired: map[identity.NoticeSourceID]notice.Pairing{},
		chosen: map[identity.NoticeSourceID]notice.Configuration{}}
}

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
	if _, err := r.find(tenant, func(s notice.Source) bool { return s.ID == id }); err == nil {
		delete(r.paired, id)
		delete(r.chosen, id)
	}
	r.sources = slices.DeleteFunc(r.sources, func(s notice.Source) bool { return s.Tenant == tenant && s.ID == id })
	r.threads = slices.DeleteFunc(r.threads, func(t notice.Thread) bool { return t.Tenant == tenant && t.Source == id })
	r.outbox = slices.DeleteFunc(r.outbox, func(x outbound) bool { return x.Tenant == tenant && x.Source == id })
	r.links = slices.DeleteFunc(r.links, func(x notice.Link) bool { return x.Tenant == tenant && x.Source == id })
	r.calls = slices.DeleteFunc(r.calls, func(x notice.Call) bool { return x.Tenant == tenant && x.Source == id })
	return nil
}

// Find implements notice.Repository.
func (r *Repository) Find(_ context.Context, tenant identity.TenantID, id identity.NoticeSourceID) (notice.Source, error) {
	return r.one(tenant, func(s notice.Source) bool { return s.ID == id })
}

// FindByHash implements notice.Repository.
func (r *Repository) FindByHash(_ context.Context, tenant identity.TenantID, hash []byte) (notice.Source, error) {
	return r.one(tenant, func(s notice.Source) bool { return bytes.Equal(s.Hash, hash) })
}

// FindMany implements notice.Repository.
func (r *Repository) FindMany(_ context.Context, tenant identity.TenantID, ids []identity.NoticeSourceID) ([]notice.Source, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(r.sources), func(s notice.Source) bool { return s.Tenant != tenant || !slices.Contains(ids, s.ID) }), nil
}

// SetKey implements notice.Repository.
func (r *Repository) SetKey(_ context.Context, s notice.Source) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i, err := r.find(s.Tenant, func(x notice.Source) bool { return x.ID == s.ID }); err == nil {
		r.sources[i].Hash, r.sources[i].Hint = s.Hash, s.Hint
	}
	return nil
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
	return r.list(page, func(s notice.Source) bool { return s.Tenant == tenant && s.Room == in })
}

// ListAll implements notice.Repository.
func (r *Repository) ListAll(_ context.Context, tenant identity.TenantID, page query.Pagination) (query.Paginated[notice.Source], error) {
	return r.list(page, func(s notice.Source) bool { return s.Tenant == tenant })
}

func (r *Repository) list(page query.Pagination, match func(notice.Source) bool) (query.Paginated[notice.Source], error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	page = page.Normalize()
	found := []notice.Source{}
	for _, s := range r.sources {
		if match(s) {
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

// Reserve implements notice.Repository.
func (r *Repository) Reserve(_ context.Context, t notice.Thread) (notice.Thread, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, err := r.find(t.Tenant, func(s notice.Source) bool { return s.ID == t.Source && s.Room == t.Room }); err != nil {
		return t, err
	}
	if i := r.thread(t); i >= 0 {
		return r.threads[i], nil
	}
	t.Message = identity.MessageID{}
	r.threads = append(r.threads, t)
	return t, nil
}

func (r *Repository) thread(t notice.Thread) int {
	return slices.IndexFunc(r.threads, func(x notice.Thread) bool {
		return x.Tenant == t.Tenant && x.Source == t.Source && x.Name == t.Name
	})
}

// Reopen implements notice.Repository.
func (r *Repository) Reopen(_ context.Context, t notice.Thread, was string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i := r.thread(t); i >= 0 && r.threads[i].Opener == was && r.threads[i].Message.IsZero() {
		r.threads[i].Opener, r.threads[i].CreatedAt = t.Opener, t.CreatedAt
	}
	return nil
}

// Began implements notice.Repository.
func (r *Repository) Began(_ context.Context, t notice.Thread) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i := r.thread(t); i >= 0 && r.threads[i].Opener == t.Opener && r.threads[i].Message.IsZero() {
		r.threads[i].Message = t.Message
	}
	return nil
}

// ForgetThread implements notice.Repository.
func (r *Repository) ForgetThread(_ context.Context, tenant identity.TenantID, message identity.MessageID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.threads = slices.DeleteFunc(r.threads, func(t notice.Thread) bool { return t.Tenant == tenant && t.Message == message })
	return nil
}

// FindThread implements notice.Repository.
func (r *Repository) FindThread(_ context.Context, tenant identity.TenantID, message identity.MessageID) (notice.Thread, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := slices.IndexFunc(r.threads, func(t notice.Thread) bool { return t.Tenant == tenant && t.Message == message })
	if i < 0 {
		return notice.Thread{}, errx.NotFound("notices not found")
	}
	return r.threads[i], nil
}

// UseThread implements notice.Repository.
func (r *Repository) UseThread(_ context.Context, tenant identity.TenantID, id identity.NoticeSourceID, name string, at time.Time) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.thread(notice.Thread{Tenant: tenant, Source: id, Name: name}) < 0 {
		return 0, nil
	}
	key, now := id.String()+name, at.Truncate(time.Minute)
	m := r.talked[key]
	if m == nil || !m.at.Equal(now) {
		m = &minute{at: now}
		r.talked[key] = m
	}
	m.n++
	return m.n, nil
}

// Update implements notice.Repository.
func (r *Repository) Update(_ context.Context, s notice.Source) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i, err := r.find(s.Tenant, func(x notice.Source) bool { return x.ID == s.ID }); err == nil {
		r.sources[i].CreatedBy, r.sources[i].Tools = s.CreatedBy, s.Tools
		r.sources[i].Recipe, r.sources[i].Events, r.sources[i].SignKey = s.Recipe, s.Events, s.SignKey
	}
	return nil
}

// Relocate implements notice.Repository.
func (r *Repository) Relocate(_ context.Context, s notice.Source) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i, err := r.find(s.Tenant, func(x notice.Source) bool { return x.ID == s.ID })
	if err != nil {
		return nil
	}
	r.sources[i].Room, r.sources[i].CreatedBy = s.Room, s.CreatedBy
	r.threads = slices.DeleteFunc(r.threads, func(t notice.Thread) bool { return t.Source == s.ID })
	r.links = slices.DeleteFunc(r.links, func(x notice.Link) bool { return x.Source == s.ID })
	return nil
}

// Seen implements notice.Repository.
func (r *Repository) Seen(_ context.Context, tenant identity.TenantID, id identity.NoticeSourceID, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i, err := r.find(tenant, func(x notice.Source) bool { return x.ID == id }); err == nil {
		r.sources[i].SeenAt = &at
	}
	return nil
}

// Queue implements notice.Repository.
func (r *Repository) Queue(_ context.Context, item notice.Outbound) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !slices.ContainsFunc(r.outbox, func(x outbound) bool { return x.Message == item.Message }) {
		r.outbox = append(r.outbox, outbound{Outbound: item})
		slices.SortFunc(r.outbox, func(a, b outbound) int { return cmp.Compare(a.Position, b.Position) })
	}
	return nil
}

// Take implements notice.Repository.
func (r *Repository) Take(_ context.Context, tenant identity.TenantID, id identity.NoticeSourceID, at, until time.Time, limit int) ([]notice.Outbound, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out, seen := []notice.Outbound{}, map[string]bool{}
	for i, x := range r.outbox {
		if x.Tenant != tenant || x.Source != id || seen[x.Thread] {
			continue
		}
		seen[x.Thread] = true
		if !x.until.After(at) && len(out) < limit {
			r.outbox[i].until = until
			out = append(out, x.Outbound)
		}
	}
	return out, nil
}

// Waiting implements notice.Repository.
func (r *Repository) Waiting(_ context.Context, tenant identity.TenantID, id identity.NoticeSourceID) ([]notice.Outbound, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []notice.Outbound{}
	for _, x := range r.outbox {
		if x.Tenant == tenant && x.Source == id {
			out = append(out, x.Outbound)
		}
	}
	return out, nil
}

// Settle implements notice.Repository.
func (r *Repository) Settle(_ context.Context, tenant identity.TenantID, id identity.NoticeSourceID, message identity.MessageID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.outbox = slices.DeleteFunc(r.outbox, func(x outbound) bool { return x.Tenant == tenant && x.Source == id && x.Message == message })
	return nil
}
