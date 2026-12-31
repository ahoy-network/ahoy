// Package personmem is an in-memory person.Repository for unit tests. The
// shared contract suite keeps it aligned with the Postgres adapter.
package personmem

import (
	"context"
	"slices"
	"sort"
	"sync"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/query"
)

// Repository is an in-memory person.Repository.
type Repository struct {
	mu   sync.Mutex
	rows []person.Person
}

var _ person.Repository = (*Repository)(nil)

// New returns an empty repository.
func New() *Repository { return &Repository{} }

// find returns the index of a person, or -1. Callers hold the lock.
func (r *Repository) find(tenant identity.TenantID, user identity.UserID) int {
	for i, x := range r.rows {
		if x.Tenant == tenant && x.User == user {
			return i
		}
	}
	return -1
}

func (r *Repository) taken(tenant identity.TenantID, handle string, except identity.UserID) bool {
	for _, x := range r.rows {
		if x.Tenant == tenant && x.Handle == handle && x.User != except {
			return true
		}
	}
	return false
}

// Create implements person.Repository.
func (r *Repository) Create(_ context.Context, p person.Person) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.find(p.Tenant, p.User) >= 0 || r.taken(p.Tenant, p.Handle, p.User) {
		return false, nil
	}
	r.rows = append(r.rows, p)
	return true, nil
}

// Find implements person.Repository.
func (r *Repository) Find(_ context.Context, tenant identity.TenantID, user identity.UserID) (person.Person, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i := r.find(tenant, user); i >= 0 {
		return r.rows[i], nil
	}
	return person.Person{}, errx.NotFound("person not found")
}

// Lock implements person.Repository. In memory there is nothing to hold.
func (r *Repository) Lock(ctx context.Context, tenant identity.TenantID, user identity.UserID) (person.Person, error) {
	return r.Find(ctx, tenant, user)
}

// FindByHandle implements person.Repository.
func (r *Repository) FindByHandle(_ context.Context, tenant identity.TenantID, handle string) (person.Person, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.rows {
		if x.Tenant == tenant && x.Handle == handle && !x.Away {
			return x, nil
		}
	}
	return person.Person{}, errx.NotFound("person not found")
}

// FindMany implements person.Repository.
func (r *Repository) FindMany(_ context.Context, tenant identity.TenantID, users []identity.UserID) ([]person.Person, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []person.Person{}
	for _, x := range r.rows {
		if x.Tenant == tenant && slices.Contains(users, x.User) {
			out = append(out, x)
		}
	}
	return out, nil
}

// List implements person.Repository.
func (r *Repository) List(_ context.Context, tenant identity.TenantID, circle identity.Circle, page query.Pagination) (query.Paginated[person.Person], error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	page = page.Normalize()
	var match []person.Person
	for _, x := range r.rows {
		if x.Tenant == tenant && !x.Away && circle.HasPerson(x.User) {
			match = append(match, x)
		}
	}
	sort.Slice(match, func(i, j int) bool { return match[i].Handle < match[j].Handle })
	out := query.Paginated[person.Person]{Items: []person.Person{}, Page: query.Page{Total: len(match), Limit: page.Limit, Offset: page.Offset}}
	if page.Offset < len(match) {
		out.Items = append(out.Items, match[page.Offset:min(page.Offset+page.Limit, len(match))]...)
	}
	return out, nil
}

// Refresh implements person.Repository.
func (r *Repository) Refresh(_ context.Context, p person.Person) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i := r.find(p.Tenant, p.User); i >= 0 && !r.rows[i].LastSeenAt.After(p.LastSeenAt) {
		x := &r.rows[i]
		x.Organization, x.Email, x.LastSeenAt = p.Organization, p.Email, p.LastSeenAt
		if !x.NameChosen {
			x.Name = p.Name
		}
	}
	return nil
}

// UpdateProfile implements person.Repository.
func (r *Repository) UpdateProfile(_ context.Context, p person.Person) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.find(p.Tenant, p.User)
	if i < 0 {
		return errx.NotFound("person not found")
	}
	r.rows[i].Profile, r.rows[i].NameChosen = p.Profile, p.NameChosen
	return nil
}

// UpdatePresence implements person.Repository.
func (r *Repository) UpdatePresence(_ context.Context, p person.Person) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.find(p.Tenant, p.User)
	if i < 0 {
		return errx.NotFound("person not found")
	}
	r.rows[i].HereAt, r.rows[i].HidesPresence = p.HereAt, p.HidesPresence
	return nil
}

// UpdateHandle implements person.Repository.
func (r *Repository) UpdateHandle(_ context.Context, tenant identity.TenantID, user identity.UserID, handle string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.find(tenant, user)
	if i < 0 {
		return errx.NotFound("person not found")
	}
	if r.taken(tenant, handle, user) {
		return errx.Conflict("handle "+handle+" is taken").WithDetail("field", "handle")
	}
	r.rows[i].Handle = handle
	return nil
}

// SetAway implements person.Repository.
func (r *Repository) SetAway(_ context.Context, tenant identity.TenantID, user identity.UserID, away bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i := r.find(tenant, user); i >= 0 {
		r.rows[i].Away = away
	}
	return nil
}
