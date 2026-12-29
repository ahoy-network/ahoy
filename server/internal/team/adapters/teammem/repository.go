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
	mu          sync.Mutex
	teams       []team.Team
	deleted     []identity.TenantID
	members     []team.Member
	doors       map[identity.TenantID]team.Door
	invitations []team.Invitation
	barred      map[identity.UserID]string // their email, for members who are Barred
}

var _ team.Store = (*Repository)(nil)

// New returns an empty repository.
func New() *Repository {
	return &Repository{doors: map[identity.TenantID]team.Door{}, barred: map[identity.UserID]string{}}
}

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
		if m.User == user && !m.JoinedAt.IsZero() && !m.Out() {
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

// Guests implements team.Repository.
func (r *Repository) Guests(_ context.Context, tenant identity.TenantID) ([]identity.UserID, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []identity.UserID
	for _, m := range r.members {
		if m.Tenant == tenant && m.Guest && !m.JoinedAt.IsZero() && !m.Out() {
			out = append(out, m.User)
		}
	}
	return out, nil
}

// Join implements team.Repository.
func (r *Repository) Join(_ context.Context, tenant identity.TenantID, user identity.UserID, at time.Time, guest bool) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.member(tenant, user)
	if i < 0 {
		r.members = append(r.members, team.Member{Tenant: tenant, User: user, JoinedAt: at, Guest: guest})
		return true, nil
	}
	if m := r.members[i]; !m.JoinedAt.IsZero() && (!m.Out() || !m.LeftAt.Before(at)) {
		return false, nil
	}
	r.members[i].JoinedAt, r.members[i].LeftAt, r.members[i].Barred, r.members[i].Guest = at, nil, false, guest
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
		if r.members[i].JoinedAt.IsZero() {
			r.members[i].JoinedAt = at
		}
	}
	return nil
}

// Bar implements team.Repository.
func (r *Repository) Bar(_ context.Context, tenant identity.TenantID, user identity.UserID, email string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i := r.member(tenant, user); i >= 0 && r.members[i].Out() {
		r.members[i].Barred, r.barred[user] = true, email
	}
	return nil
}

// Barred implements team.Repository.
func (r *Repository) Barred(_ context.Context, tenant identity.TenantID, email string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return email != "" && slices.ContainsFunc(r.members, func(m team.Member) bool {
		return m.Tenant == tenant && m.Barred && r.barred[m.User] == email
	}), nil
}

// MarkRole implements team.Repository.
func (r *Repository) MarkRole(_ context.Context, tenant identity.TenantID, user identity.UserID, at time.Time, guest bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i := r.member(tenant, user); i >= 0 {
		r.members[i].RoleChangedAt, r.members[i].Guest = &at, guest
	} else {
		r.members = append(r.members, team.Member{Tenant: tenant, User: user, RoleChangedAt: &at, Guest: guest})
	}
	return nil
}

// Door implements team.Repository.
func (r *Repository) Door(ctx context.Context, tenant identity.TenantID) (team.Door, error) {
	if _, err := r.Get(ctx, tenant); err != nil {
		return team.Door{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if d, ok := r.doors[tenant]; ok {
		return d, nil
	}
	return team.Door{Policy: team.InviteApproval}, nil
}

// SetDoor implements team.Repository.
func (r *Repository) SetDoor(_ context.Context, tenant identity.TenantID, door team.Door) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.doors[tenant] = door
	return nil
}

func copied(i team.Invitation) team.Invitation {
	i.Rooms, i.TokenHash = slices.Clone(i.Rooms), slices.Clone(i.TokenHash)
	return i
}

// AddInvitation implements team.Repository.
func (r *Repository) AddInvitation(_ context.Context, i team.Invitation) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.invitations = append(r.invitations, copied(i))
	return nil
}

func errNoInvitation() error { return errx.NotFound("invitation not found") }

// UpdateInvitation implements team.Repository.
func (r *Repository) UpdateInvitation(_ context.Context, i team.Invitation) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	at := slices.IndexFunc(r.invitations, func(o team.Invitation) bool { return o.Tenant == i.Tenant && o.ID == i.ID })
	if at < 0 {
		return errNoInvitation()
	}
	o := &r.invitations[at]
	i = copied(i)
	o.State, o.Uses, o.ExpiresAt, o.DecidedBy, o.ProviderID, o.TokenHash = i.State, i.Uses, i.ExpiresAt, i.DecidedBy, i.ProviderID, i.TokenHash
	return nil
}

func (r *Repository) invitation(match func(team.Invitation) bool) (team.Invitation, error) {
	if found := r.matching(match); len(found) > 0 {
		return found[0], nil
	}
	return team.Invitation{}, errNoInvitation()
}

func (r *Repository) matching(match func(team.Invitation) bool) []team.Invitation {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []team.Invitation{}
	for _, i := range r.invitations {
		if match(i) {
			out = append(out, copied(i))
		}
	}
	slices.SortStableFunc(out, func(a, b team.Invitation) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out
}

// Invitation implements team.Repository.
func (r *Repository) Invitation(_ context.Context, tenant identity.TenantID, id identity.InvitationID) (team.Invitation, error) {
	return r.invitation(func(i team.Invitation) bool { return i.Tenant == tenant && i.ID == id })
}

// Invitations implements team.Repository.
func (r *Repository) Invitations(_ context.Context, tenant identity.TenantID) ([]team.Invitation, error) {
	return r.matching(func(i team.Invitation) bool {
		live := i.State == team.InvitationProposed || i.State == team.InvitationOpen
		return i.Tenant == tenant && (live || (i.State == team.InvitationDeclined && !i.DecidedBy.IsZero()))
	}), nil
}

// FindInvitationByToken implements team.Finder.
func (r *Repository) FindInvitationByToken(_ context.Context, hash []byte) (team.Invitation, error) {
	return r.invitation(func(i team.Invitation) bool { return len(hash) > 0 && slices.Equal(i.TokenHash, hash) })
}

// InvitationsFor implements team.Finder.
func (r *Repository) InvitationsFor(_ context.Context, email string) ([]team.Invitation, error) {
	return r.matching(func(i team.Invitation) bool {
		return i.Kind == team.InvitationEmail && i.Email == email && i.State == team.InvitationOpen
	}), nil
}
