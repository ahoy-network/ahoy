// Package pushmem is the in-memory twin of pushpg, for tests.
package pushmem

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/push"
)

type person struct {
	tenant identity.TenantID
	user   identity.UserID
}

// Repository keeps everything in memory.
type Repository struct {
	mu          sync.Mutex
	devices     map[identity.PushDeviceID]push.Device
	notices     map[identity.PushNoticeID]push.Notice
	preferences map[person]push.Preferences
}

var (
	_ push.Repository = (*Repository)(nil)
	_ push.Finder     = (*Repository)(nil)
)

// New returns an empty Repository.
func New() *Repository {
	return &Repository{devices: map[identity.PushDeviceID]push.Device{}, notices: map[identity.PushNoticeID]push.Notice{}, preferences: map[person]push.Preferences{}}
}

func (r *Repository) drop(id identity.PushDeviceID) {
	delete(r.devices, id)
	maps.DeleteFunc(r.notices, func(_ identity.PushNoticeID, n push.Notice) bool { return n.Device == id })
}

func (r *Repository) save(d push.Device) {
	for id, other := range r.devices {
		if id != d.ID && other.Endpoint == d.Endpoint {
			r.drop(id)
		}
	}
	r.devices[d.ID] = d
}

// AddDevice implements push.Repository.
func (r *Repository) AddDevice(_ context.Context, d push.Device) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.save(d)
	return nil
}

// RenewDevice implements push.Repository.
func (r *Repository) RenewDevice(_ context.Context, d push.Device) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if have, ok := r.devices[d.ID]; !ok || have.User != d.User {
		return false, nil
	}
	r.save(d)
	return true, nil
}

// DeleteIdle implements push.Finder.
func (r *Repository) DeleteIdle(_ context.Context, before time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, d := range r.devices {
		if d.SeenAt.Before(before) {
			r.drop(id)
		}
	}
	return nil
}

// DeleteDevice implements push.Repository.
func (r *Repository) DeleteDevice(_ context.Context, d push.Device) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if have, ok := r.devices[d.ID]; !ok || have.User != d.User {
		return false, nil
	}
	r.drop(d.ID)
	return true, nil
}

// Devices implements push.Finder.
func (r *Repository) Devices(_ context.Context, user identity.UserID, since time.Time) ([]push.Device, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []push.Device{}
	for _, d := range r.devices {
		if d.User == user && d.SeenAt.After(since) {
			out = append(out, d)
		}
	}
	slices.SortFunc(out, func(a, b push.Device) int { return b.SeenAt.Compare(a.SeenAt) })
	return out, nil
}

// Preferences implements push.Repository.
func (r *Repository) Preferences(_ context.Context, tenant identity.TenantID, user identity.UserID) (push.Preferences, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p, ok := r.preferences[person{tenant, user}]; ok {
		return p, nil
	}
	return push.Everything(), nil
}

// SetPreferences implements push.Repository.
func (r *Repository) SetPreferences(_ context.Context, tenant identity.TenantID, user identity.UserID, p push.Preferences) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.preferences[person{tenant, user}] = p
	return nil
}

// AddNotice implements push.Repository.
func (r *Repository) AddNotice(_ context.Context, n push.Notice) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.devices[n.Device]; !ok {
		return nil
	}
	for _, have := range r.notices {
		if have.Device == n.Device && have.Subject == n.Subject {
			return nil
		}
	}
	r.notices[n.ID] = n
	return nil
}

// Postpone implements push.Repository.
func (r *Repository) Postpone(_ context.Context, n push.Notice) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if have, ok := r.notices[n.ID]; ok && have.Tenant == n.Tenant {
		have.DueAt = n.DueAt
		r.notices[n.ID] = have
	}
	return nil
}

// DeleteNotice implements push.Repository.
func (r *Repository) DeleteNotice(_ context.Context, n push.Notice) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.notices[n.ID].Tenant == n.Tenant {
		delete(r.notices, n.ID)
	}
	return nil
}

// Take implements push.Finder.
func (r *Repository) Take(_ context.Context, now, until time.Time, limit int) ([]push.Taken, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	due := []push.Notice{}
	for _, n := range r.notices {
		if !n.DueAt.After(now) {
			due = append(due, n)
		}
	}
	slices.SortFunc(due, func(a, b push.Notice) int {
		return cmp.Or(a.DueAt.Compare(b.DueAt), cmp.Compare(a.ID.String(), b.ID.String()))
	})
	out := []push.Taken{}
	for _, n := range due[:min(limit, len(due))] {
		n.DueAt = until
		n.Attempts++
		r.notices[n.ID] = n
		out = append(out, push.Taken{Notice: n, Device: r.devices[n.Device]})
	}
	return out, nil
}
