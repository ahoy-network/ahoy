// Package schedulemem is an in-memory schedule.Repository for unit tests. The
// shared contract suite keeps it aligned with the Postgres adapter.
package schedulemem

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/schedule"
)

// Repository is an in-memory schedule.Repository.
type Repository struct {
	mu  sync.Mutex
	all []schedule.Schedule
}

var (
	_ schedule.Repository = (*Repository)(nil)
	_ schedule.Finder     = (*Repository)(nil)
)

// New returns an empty repository.
func New() *Repository { return &Repository{} }

func (r *Repository) find(tenant identity.TenantID, id identity.ScheduleID) int {
	return slices.IndexFunc(r.all, func(s schedule.Schedule) bool { return s.Tenant == tenant && s.ID == id })
}

func (r *Repository) filter(match func(schedule.Schedule) bool) []schedule.Schedule {
	out := []schedule.Schedule{}
	for _, s := range r.all {
		if match(s) {
			out = append(out, s)
		}
	}
	slices.SortFunc(out, func(a, b schedule.Schedule) int {
		if c := a.NextAt.Compare(b.NextAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID.String(), b.ID.String())
	})
	return out
}

// Create implements schedule.Repository.
func (r *Repository) Create(_ context.Context, s schedule.Schedule) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.all = append(r.all, s)
	return nil
}

// Lock implements schedule.Repository, without holding anything.
func (r *Repository) Lock(_ context.Context, tenant identity.TenantID, id identity.ScheduleID) (schedule.Schedule, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i := r.find(tenant, id); i >= 0 {
		return r.all[i], nil
	}
	return schedule.Schedule{}, errx.NotFound("scheduled message not found")
}

// Update implements schedule.Repository.
func (r *Repository) Update(_ context.Context, s schedule.Schedule) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i := r.find(s.Tenant, s.ID); i >= 0 {
		r.all[i].NextAt, r.all[i].ClaimedUntil, r.all[i].StoppedAt = s.NextAt, s.ClaimedUntil, s.StoppedAt
	}
	return nil
}

// Delete implements schedule.Repository.
func (r *Repository) Delete(_ context.Context, tenant identity.TenantID, id identity.ScheduleID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i := r.find(tenant, id); i >= 0 {
		r.all = slices.Delete(r.all, i, i+1)
	}
	return nil
}

// List implements schedule.Repository.
func (r *Repository) List(_ context.Context, tenant identity.TenantID, in identity.RoomID, user identity.UserID, page query.Pagination) (query.Paginated[schedule.Schedule], error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	page = page.Normalize()
	found := r.filter(func(s schedule.Schedule) bool { return s.Tenant == tenant && s.Room == in && s.User == user })
	out := query.Paginated[schedule.Schedule]{Items: found[min(page.Offset, len(found)):min(page.Offset+page.Limit, len(found))]}
	out.Page.Limit, out.Page.Offset, out.Page.Total = page.Limit, page.Offset, len(found)
	return out, nil
}

// Due implements schedule.Finder.
func (r *Repository) Due(_ context.Context, now time.Time, limit int) ([]schedule.Due, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	since := func(s schedule.Schedule) time.Time {
		if s.ClaimedUntil != nil {
			return *s.ClaimedUntil
		}
		return s.NextAt
	}
	ready := r.filter(func(s schedule.Schedule) bool { return s.Ready(now) })
	slices.SortStableFunc(ready, func(a, b schedule.Schedule) int { return since(a).Compare(since(b)) })
	out := []schedule.Due{}
	for _, s := range ready {
		if len(out) < limit {
			out = append(out, schedule.Due{Tenant: s.Tenant, ID: s.ID})
		}
	}
	return out, nil
}
