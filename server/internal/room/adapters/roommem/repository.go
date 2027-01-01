// Package roommem is an in-memory room.Repository for unit tests. The shared
// contract suite keeps it aligned with the Postgres adapter.
package roommem

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// Repository is an in-memory room.Repository.
type Repository struct {
	mu          sync.Mutex
	rooms       []room.Room
	members     []room.Member
	invitations []room.Invitation
	creation    map[identity.TenantID]room.Creation
}

var _ room.Repository = (*Repository)(nil)

// New returns an empty repository.
func New() *Repository { return &Repository{creation: map[identity.TenantID]room.Creation{}} }

// Creation implements room.Repository.
func (r *Repository) Creation(_ context.Context, tenant identity.TenantID) (room.Creation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if c, ok := r.creation[tenant]; ok {
		c.People = slices.Clone(c.People)
		return c, nil
	}
	return room.DefaultCreation(), nil
}

// SaveCreation implements room.Repository.
func (r *Repository) SaveCreation(_ context.Context, tenant identity.TenantID, c room.Creation) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	c.People = slices.Clone(c.People)
	r.creation[tenant] = c
	return nil
}

// The helpers below expect the caller to hold the lock.

func (r *Repository) room(tenant identity.TenantID, id identity.RoomID) int {
	return slices.IndexFunc(r.rooms, func(x room.Room) bool { return x.Tenant == tenant && x.ID == id })
}

func (r *Repository) slugTaken(x room.Room) bool {
	return slices.ContainsFunc(r.rooms, func(o room.Room) bool {
		return x.Kind == room.KindRoom && o.Kind == x.Kind && o.Tenant == x.Tenant && o.Slug == x.Slug && o.ID != x.ID
	})
}

func (r *Repository) dm(tenant identity.TenantID, key string) int {
	return slices.IndexFunc(r.rooms, func(x room.Room) bool { return x.Kind == room.KindDM && x.Tenant == tenant && x.DMKey == key })
}

func (r *Repository) member(tenant identity.TenantID, id identity.MemberID) int {
	return slices.IndexFunc(r.members, func(m room.Member) bool { return m.Tenant == tenant && m.ID == id })
}

// roleIn is the role of a person in a room, empty when they are not in it.
func (r *Repository) roleIn(id identity.RoomID, user identity.UserID) room.Role {
	for _, m := range r.members {
		if m.Room == id && m.Kind == room.KindPerson && m.User == user {
			return m.Role
		}
	}
	return ""
}

func (r *Repository) hasOwner(id identity.RoomID, except identity.MemberID) bool {
	return slices.ContainsFunc(r.members, func(m room.Member) bool {
		return m.Room == id && m.Role == room.RoleOwner && m.ID != except
	})
}

// selectMembers returns the matching members of a room.
func (r *Repository) selectMembers(tenant identity.TenantID, id identity.RoomID, match func(room.Member) bool) []room.Member {
	return r.search(tenant, func(m room.Member) bool { return m.Room == id && match(m) })
}

// search returns the matching members, ordered, with their owner's role.
func (r *Repository) search(tenant identity.TenantID, match func(room.Member) bool) []room.Member {
	out := []room.Member{}
	for _, m := range r.members {
		if m.Tenant != tenant || !match(m) {
			continue
		}
		m.OwnerRole = ""
		if m.Kind == room.KindAgent {
			m.OwnerRole = r.roleIn(m.Room, m.User)
		}
		out = append(out, m)
	}
	rank := func(role room.Role) int { return slices.Index(room.Roles(), role) }
	slices.SortFunc(out, func(a, b room.Member) int {
		return cmp.Or(
			-strings.Compare(string(a.Kind), string(b.Kind)),
			cmp.Compare(rank(a.Role), rank(b.Role)),
			a.JoinedAt.Compare(b.JoinedAt),
			strings.Compare(a.ID.String(), b.ID.String()),
		)
	})
	return out
}

func paged[T any](items []T, page query.Pagination) query.Paginated[T] {
	page = page.Normalize()
	from := min(page.Offset, len(items))
	to := min(from+page.Limit, len(items))
	return query.Paginated[T]{Items: items[from:to], Page: query.Page{Total: len(items), Limit: page.Limit, Offset: page.Offset}}
}

// Create implements room.Repository.
func (r *Repository) Create(_ context.Context, x room.Room) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.slugTaken(x) {
		return errx.Conflict("there is already a channel #"+x.Slug).WithDetail("field", "slug")
	}
	if x.Kind == room.KindDM && r.dm(x.Tenant, x.DMKey) >= 0 {
		return errx.Conflict("the direct message already exists")
	}
	r.rooms = append(r.rooms, x)
	return nil
}

// Update implements room.Repository.
func (r *Repository) Update(_ context.Context, x room.Room) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.room(x.Tenant, x.ID)
	if i < 0 {
		return errx.NotFound("conversation not found")
	}
	if r.slugTaken(x) {
		return errx.Conflict("there is already a channel #"+x.Slug).WithDetail("field", "slug")
	}
	r.rooms[i].Settings, r.rooms[i].Default, r.rooms[i].UpdatedAt = x.Settings, x.Default, x.UpdatedAt
	return nil
}

// SetDMKey implements room.Repository.
func (r *Repository) SetDMKey(_ context.Context, tenant identity.TenantID, id identity.RoomID, key string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.room(tenant, id)
	if i < 0 || r.rooms[i].Kind != room.KindDM {
		return errx.NotFound("direct message not found")
	}
	if r.dm(tenant, key) >= 0 {
		return errx.Conflict("the direct message already exists")
	}
	r.rooms[i].DMKey = key
	return nil
}

// Delete implements room.Repository.
func (r *Repository) Delete(_ context.Context, tenant identity.TenantID, id identity.RoomID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.room(tenant, id)
	if i < 0 {
		return errx.NotFound("conversation not found")
	}
	r.rooms = slices.Delete(r.rooms, i, i+1)
	r.members = slices.DeleteFunc(r.members, func(m room.Member) bool { return m.Room == id })
	r.invitations = slices.DeleteFunc(r.invitations, func(i room.Invitation) bool { return i.Room == id })
	return nil
}

// Lock implements room.Repository, without holding anything.
func (r *Repository) Lock(ctx context.Context, tenant identity.TenantID, id identity.RoomID) (room.Room, error) {
	return r.Find(ctx, tenant, id)
}

// FindDM implements room.Repository.
func (r *Repository) FindDM(_ context.Context, tenant identity.TenantID, key string) (room.Room, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.dm(tenant, key)
	if i < 0 {
		return room.Room{}, errx.NotFound("direct message not found")
	}
	return r.rooms[i], nil
}

// Find implements room.Repository.
func (r *Repository) Find(_ context.Context, tenant identity.TenantID, id identity.RoomID) (room.Room, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.room(tenant, id)
	if i < 0 {
		return room.Room{}, errx.NotFound("conversation not found")
	}
	return r.rooms[i], nil
}

// FindMany implements room.Repository.
func (r *Repository) FindMany(_ context.Context, tenant identity.TenantID, ids []identity.RoomID) ([]room.Room, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []room.Room{}
	for _, x := range r.rooms {
		if x.Tenant == tenant && slices.Contains(ids, x.ID) {
			out = append(out, x)
		}
	}
	return out, nil
}

// views returns the rooms of the tenant viewer can see, by slug.
func (r *Repository) views(tenant identity.TenantID, viewer identity.UserID) []room.View {
	out := []room.View{}
	for _, x := range r.rooms {
		v := room.View{Room: x, Role: r.roleIn(x.ID, viewer)}
		if x.Tenant != tenant || (v.Role == "" && x.Visibility == room.VisibilityPrivate) {
			continue
		}
		for _, m := range r.members {
			switch {
			case m.Room != x.ID:
			case m.Kind == room.KindPerson:
				v.People++
			default:
				v.Agents++
			}
		}
		out = append(out, v)
	}
	slices.SortFunc(out, func(a, b room.View) int {
		return cmp.Or(strings.Compare(a.Slug, b.Slug), b.CreatedAt.Compare(a.CreatedAt), strings.Compare(a.ID.String(), b.ID.String()))
	})
	return out
}

// View implements room.Repository.
func (r *Repository) View(_ context.Context, tenant identity.TenantID, viewer identity.UserID, id identity.RoomID) (room.View, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, v := range r.views(tenant, viewer) {
		if v.ID == id {
			return v, nil
		}
	}
	return room.View{}, errx.NotFound("conversation not found")
}

// List implements room.Repository.
func (r *Repository) List(_ context.Context, tenant identity.TenantID, viewer identity.UserID, filter room.Filter, page query.Pagination) (query.Paginated[room.View], error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	views := slices.DeleteFunc(r.views(tenant, viewer), func(v room.View) bool {
		return v.Kind != filter.Kind || (filter.Joined != nil && (v.Role != "") != *filter.Joined)
	})
	return paged(views, page), nil
}

// AddMember implements room.Repository.
func (r *Repository) AddMember(_ context.Context, m room.Member) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.members {
		if x.Room == m.Room && x.Kind == m.Kind && x.Workspace == m.Workspace && (m.Kind == room.KindAgent || x.User == m.User) {
			return errx.Conflict("already in the conversation")
		}
	}
	if m.Role == room.RoleOwner && r.hasOwner(m.Room, m.ID) {
		return errx.Conflict("the channel already has an owner")
	}
	r.members = append(r.members, m)
	return nil
}

func (r *Repository) one(tenant identity.TenantID, id identity.RoomID, match func(room.Member) bool) (room.Member, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	found := r.selectMembers(tenant, id, match)
	if len(found) == 0 {
		return room.Member{}, errx.NotFound("member not found")
	}
	return found[0], nil
}

// FindMember implements room.Repository.
func (r *Repository) FindMember(_ context.Context, tenant identity.TenantID, id identity.RoomID, member identity.MemberID) (room.Member, error) {
	return r.one(tenant, id, func(m room.Member) bool { return m.ID == member })
}

// FindPerson implements room.Repository.
func (r *Repository) FindPerson(_ context.Context, tenant identity.TenantID, id identity.RoomID, user identity.UserID) (room.Member, error) {
	return r.one(tenant, id, func(m room.Member) bool { return m.Kind == room.KindPerson && m.User == user })
}

// FindAgent implements room.Repository.
func (r *Repository) FindAgent(_ context.Context, tenant identity.TenantID, id identity.RoomID, workspace identity.WorkspaceID) (room.Member, error) {
	return r.one(tenant, id, func(m room.Member) bool { return m.Kind == room.KindAgent && m.Workspace == workspace })
}

// Shared implements room.Repository.
func (r *Repository) Shared(_ context.Context, tenant identity.TenantID, user identity.UserID, workspace identity.WorkspaceID) (room.Member, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	found := r.search(tenant, func(m room.Member) bool {
		return m.Kind == room.KindAgent && m.Workspace == workspace && r.roleIn(m.Room, user) != ""
	})
	if len(found) == 0 {
		return room.Member{}, errx.NotFound("member not found")
	}
	return found[0], nil
}

// Companions implements room.Repository.
func (r *Repository) Companions(_ context.Context, tenant identity.TenantID, user identity.UserID) ([]room.Participant, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []room.Participant
	for _, m := range r.search(tenant, func(m room.Member) bool { return r.roleIn(m.Room, user) != "" }) {
		if p := m.Participant(); p != (room.Participant{User: user}) && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out, nil
}

// InRooms implements room.Repository.
func (r *Repository) InRooms(_ context.Context, tenant identity.TenantID, user identity.UserID) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.ContainsFunc(r.rooms, func(x room.Room) bool {
		return x.Tenant == tenant && x.Kind == room.KindRoom && r.roleIn(x.ID, user) != ""
	}), nil
}

// MembershipsOf implements room.Repository.
func (r *Repository) MembershipsOf(_ context.Context, tenant identity.TenantID, user identity.UserID) ([]room.Member, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.search(tenant, func(m room.Member) bool { return m.Kind == room.KindPerson && m.User == user }), nil
}

// MembershipsOfAgent implements room.Repository.
func (r *Repository) MembershipsOfAgent(_ context.Context, tenant identity.TenantID, workspace identity.WorkspaceID) ([]room.Member, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.search(tenant, func(m room.Member) bool { return m.Kind == room.KindAgent && m.Workspace == workspace }), nil
}

// PeopleIn implements room.Repository.
func (r *Repository) PeopleIn(_ context.Context, tenant identity.TenantID, id identity.RoomID, users []identity.UserID) ([]identity.UserID, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []identity.UserID
	for _, m := range r.selectMembers(tenant, id, func(m room.Member) bool { return m.Kind == room.KindPerson }) {
		if slices.Contains(users, m.User) {
			out = append(out, m.User)
		}
	}
	return out, nil
}

// MembersOf implements room.Repository.
func (r *Repository) MembersOf(_ context.Context, tenant identity.TenantID, rooms []identity.RoomID) ([]room.Member, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.search(tenant, func(m room.Member) bool { return slices.Contains(rooms, m.Room) }), nil
}

// AgentsOf implements room.Repository.
func (r *Repository) AgentsOf(_ context.Context, tenant identity.TenantID, id identity.RoomID, owner identity.UserID) ([]room.Member, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.selectMembers(tenant, id, func(m room.Member) bool { return m.Kind == room.KindAgent && m.User == owner }), nil
}

// Members implements room.Repository.
func (r *Repository) Members(_ context.Context, tenant identity.TenantID, id identity.RoomID, page query.Pagination) (query.Paginated[room.Member], error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return paged(r.selectMembers(tenant, id, func(room.Member) bool { return true }), page), nil
}

// UpdateRole implements room.Repository.
func (r *Repository) UpdateRole(_ context.Context, tenant identity.TenantID, id identity.MemberID, role room.Role) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.member(tenant, id)
	if i < 0 {
		return errx.NotFound("member not found")
	}
	if role == room.RoleOwner && r.hasOwner(r.members[i].Room, id) {
		return errx.Conflict("the channel already has an owner")
	}
	r.members[i].Role = role
	return nil
}

// UpdateHears implements room.Repository.
func (r *Repository) UpdateHears(_ context.Context, tenant identity.TenantID, id identity.MemberID, hears room.Hears) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.member(tenant, id)
	if i < 0 {
		return errx.NotFound("member not found")
	}
	r.members[i].Hears = hears
	return nil
}

// UpdateTrusted implements room.Repository.
func (r *Repository) UpdateTrusted(_ context.Context, tenant identity.TenantID, id identity.MemberID, trusted bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.member(tenant, id)
	if i < 0 {
		return errx.NotFound("member not found")
	}
	r.members[i].Trusted = trusted
	return nil
}

// RemoveMember implements room.Repository.
func (r *Repository) RemoveMember(_ context.Context, tenant identity.TenantID, id identity.MemberID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.member(tenant, id)
	if i < 0 {
		return errx.NotFound("member not found")
	}
	r.members = slices.Delete(r.members, i, i+1)
	return nil
}

// Defaults implements room.Repository.
func (r *Repository) Defaults(_ context.Context, tenant identity.TenantID) ([]room.Room, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []room.Room{}
	for _, x := range r.rooms {
		if x.Tenant == tenant && x.Default {
			out = append(out, x)
		}
	}
	slices.SortFunc(out, func(a, b room.Room) int { return strings.Compare(a.Slug, b.Slug) })
	return out, nil
}

// Empty implements room.Repository.
func (r *Repository) Empty(_ context.Context, tenant identity.TenantID) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return !slices.ContainsFunc(r.rooms, func(x room.Room) bool { return x.Tenant == tenant && x.Kind == room.KindRoom }), nil
}
