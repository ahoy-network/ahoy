// Package teammem is team.Repository in memory, for tests.
package teammem

import (
	"cmp"
	"context"
	"slices"
	"sync"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/team"
)

// Repository keeps teams and members in memory.
type Repository struct {
	mu      sync.Mutex
	teams   []team.Team
	deleted []identity.TenantID
	members []team.Member
}

var _ team.Store = (*Repository)(nil)

// New returns an empty repository.
func New() *Repository { return &Repository{} }

// Create implements team.Repository.
func (r *Repository) Create(_ context.Context, t team.Team) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, o := range r.teams {
		if o.Tenant == t.Tenant || o.Organization == t.Organization || o.Slug == t.Slug {
			return false, nil
		}
	}
	r.teams = append(r.teams, t)
	return true, nil
}

// Update implements team.Repository.
func (r *Repository) Update(_ context.Context, t team.Team) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	at := -1
	for i, o := range r.teams {
		if o.Tenant == t.Tenant {
			if r.alive(o) {
				at = i
			}
		} else if o.Organization == t.Organization {
			return errx.Conflict("this organization belongs to another server")
		}
	}
	if at < 0 {
		return team.ErrNoTeam()
	}
	r.teams[at].Organization, r.teams[at].Name = t.Organization, t.Name
	return nil
}

func (r *Repository) alive(t team.Team) bool { return !slices.Contains(r.deleted, t.Tenant) }

// Lock implements team.Repository, without holding anything.
func (r *Repository) Lock(ctx context.Context, tenant identity.TenantID) (team.Team, error) {
	return r.Get(ctx, tenant)
}

// Delete implements team.Repository.
func (r *Repository) Delete(_ context.Context, tenant identity.TenantID, _ time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.deleted = append(r.deleted, tenant)
	return nil
}

func (r *Repository) one(match func(team.Team) bool) (team.Team, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i := slices.IndexFunc(r.teams, func(t team.Team) bool { return r.alive(t) && match(t) }); i >= 0 {
		return r.teams[i], nil
	}
	return team.Team{}, team.ErrNoTeam()
}

// Get implements team.Repository.
func (r *Repository) Get(_ context.Context, tenant identity.TenantID) (team.Team, error) {
	return r.one(func(t team.Team) bool { return t.Tenant == tenant })
}

// FindBySlug implements team.Repository.
func (r *Repository) FindBySlug(_ context.Context, slug string) (team.Team, error) {
	return r.one(func(t team.Team) bool { return t.Slug == slug })
}

// FindByOrganization implements team.Repository.
func (r *Repository) FindByOrganization(_ context.Context, organization identity.OrganizationID) (team.Team, error) {
	return r.one(func(t team.Team) bool { return t.Organization == organization })
}

// ListByUser implements team.Repository.
func (r *Repository) ListByUser(_ context.Context, user identity.UserID) ([]team.Team, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	joined := map[identity.TenantID]time.Time{}
	for _, m := range r.members {
		if m.User == user && !m.Out() {
			joined[m.Tenant] = m.JoinedAt
		}
	}
	var out []team.Team
	for _, t := range r.teams {
		if _, in := joined[t.Tenant]; in && r.alive(t) {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b team.Team) int {
		return cmp.Or(joined[a.Tenant].Compare(joined[b.Tenant]), cmp.Compare(a.Slug, b.Slug))
	})
	return out, nil
}

func (r *Repository) member(tenant identity.TenantID, user identity.UserID) int {
	return slices.IndexFunc(r.members, func(m team.Member) bool { return m.Tenant == tenant && m.User == user })
}

// Member implements team.Repository.
func (r *Repository) Member(_ context.Context, tenant identity.TenantID, user identity.UserID) (team.Member, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i := r.member(tenant, user); i >= 0 {
		return r.members[i], nil
	}
	return team.Member{}, errx.NotFound("this person has not been in the server")
}

// Join implements team.Repository.
func (r *Repository) Join(_ context.Context, tenant identity.TenantID, user identity.UserID, at time.Time) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.member(tenant, user)
	if i < 0 {
		r.members = append(r.members, team.Member{Tenant: tenant, User: user, JoinedAt: at})
		return true, nil
	}
	if m := r.members[i]; !m.Out() || !m.LeftAt.Before(at) {
		return false, nil
	}
	r.members[i].JoinedAt, r.members[i].LeftAt = at, nil
	return true, nil
}

// Leave implements team.Repository.
func (r *Repository) Leave(_ context.Context, tenant identity.TenantID, user identity.UserID, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i := r.member(tenant, user); i < 0 {
		r.members = append(r.members, team.Member{Tenant: tenant, User: user, JoinedAt: at, LeftAt: &at})
	} else if !r.members[i].Out() && !r.members[i].JoinedAt.After(at) {
		r.members[i].LeftAt = &at
	}
	return nil
}

// MarkRole implements team.Repository.
func (r *Repository) MarkRole(_ context.Context, tenant identity.TenantID, user identity.UserID, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i := r.member(tenant, user); i >= 0 {
		r.members[i].RoleChangedAt = &at
	}
	return nil
}
