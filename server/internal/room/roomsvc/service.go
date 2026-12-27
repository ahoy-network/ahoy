// Package roomsvc implements room.Commands and room.Queries.
package roomsvc

import (
	"context"
	"errors"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/platform"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

// Deps are what the service needs. People and Workspaces say who can be added
// and how members are called.
type Deps struct {
	Repository room.Repository
	People     person.Queries
	Workspaces workspace.Queries
	Plans      platform.Plans
	Tx         txn.Runner
	Events     event.Publisher
}

// Service orchestrates room use cases.
type Service struct {
	repo       room.Repository
	people     person.Queries
	workspaces workspace.Queries
	plans      platform.Plans
	tx         txn.Runner
	events     event.Publisher
	now        func() time.Time
}

var (
	_ room.Commands = (*Service)(nil)
	_ room.Queries  = (*Service)(nil)
)

// New builds the service.
func New(d Deps) *Service {
	return &Service{
		repo: d.Repository, people: d.People, workspaces: d.Workspaces, plans: d.Plans, tx: d.Tx, events: d.Events,
		now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
	}
}

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

func isNotFound(err error) bool {
	var ex *errx.Error
	return errors.As(err, &ex) && ex.Type == errx.TypeNotFound
}

// enter locks the room and returns it with user's membership. Someone outside
// gets NotFound for a private room, and Forbidden for one they can see.
func (s *Service) enter(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID) (room.Room, room.Member, error) {
	r, err := s.repo.Lock(ctx, tenant, id)
	if err != nil {
		return room.Room{}, room.Member{}, err
	}
	me, err := s.repo.FindPerson(ctx, tenant, id, user)
	if isNotFound(err) {
		if r.Visibility == room.VisibilityPrivate {
			return room.Room{}, room.Member{}, errx.NotFound("room not found")
		}
		return room.Room{}, room.Member{}, errx.Forbidden("you are not a member of this room")
	}
	return r, me, err
}

// authorize is enter for a member whose role allows the action.
func (s *Service) authorize(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, action room.Action) (room.Room, room.Member, error) {
	r, me, err := s.enter(ctx, tenant, user, id)
	if err == nil && !me.Role.Can(action) {
		err = errx.Forbidden("your role in this room does not allow it")
	}
	return r, me, err
}

// Create makes user the owner of a new room.
func (s *Service) Create(ctx context.Context, tenant identity.TenantID, user identity.UserID, input room.Settings) (room.View, error) {
	if err := input.Validate(); err != nil {
		return room.View{}, err
	}
	if err := s.plans.Allow(ctx, tenant, platform.ResourceRoom, 1); err != nil {
		return room.View{}, err
	}
	r := room.New(tenant, input, s.now())
	var view room.View
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Create(ctx, r); err != nil {
			return err
		}
		if err := s.repo.AddMember(ctx, s.person(r, user, tenant, room.RoleOwner, user)); err != nil {
			return err
		}
		if err := s.events.Publish(ctx, room.NewCreated(r, user)); err != nil {
			return err
		}
		var err error
		view, err = s.repo.View(ctx, tenant, user, r.ID)
		return err
	})
	return view, err
}

func (s *Service) person(r room.Room, user identity.UserID, own identity.TenantID, role room.Role, by identity.UserID) room.Member {
	return room.Member{
		ID: identity.NewMemberID(), Tenant: r.Tenant, Room: r.ID, Kind: room.KindPerson, MemberTenant: own,
		User: user, Role: role, AddedBy: by, JoinedAt: s.now(),
	}
}

// Update changes the settings.
func (s *Service) Update(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, input room.Update) (room.View, error) {
	if err := input.Validate(); err != nil {
		return room.View{}, err
	}
	var view room.View
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		r, _, err := s.authorize(ctx, tenant, user, id, room.ActionManage)
		if err != nil {
			return err
		}
		merged, changed := input.Apply(r.Settings)
		if err := merged.Validate(); err != nil {
			return err
		}
		if len(changed) > 0 {
			r.Settings, r.UpdatedAt = merged, s.now()
			if err := s.repo.Update(ctx, r); err != nil {
				return err
			}
			if err := s.events.Publish(ctx, room.NewUpdated(r, user, changed)); err != nil {
				return err
			}
		}
		view, err = s.repo.View(ctx, tenant, user, id)
		return err
	})
	return view, err
}

// Delete removes the room with its members.
func (s *Service) Delete(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		r, _, err := s.authorize(ctx, tenant, user, id, room.ActionDelete)
		if err != nil {
			return err
		}
		if err := s.repo.Delete(ctx, tenant, id); err != nil {
			return err
		}
		return s.events.Publish(ctx, room.NewDeleted(r, user, s.now()))
	})
}

// Transfer makes another person of the room its owner.
func (s *Service) Transfer(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, to identity.MemberID) (room.View, error) {
	var view room.View
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		r, me, err := s.authorize(ctx, tenant, user, id, room.ActionTransfer)
		if err != nil {
			return err
		}
		next, err := s.repo.FindMember(ctx, tenant, id, to)
		if err != nil {
			return err
		}
		if next.Kind != room.KindPerson || next.ID == me.ID {
			return errx.Validation("the new owner must be another person of the room").WithDetail("field", "member_id")
		}
		// In this order: a room never has two owners.
		if err := s.repo.UpdateRole(ctx, tenant, me.ID, room.RoleAdmin); err != nil {
			return err
		}
		if err := s.repo.UpdateRole(ctx, tenant, next.ID, room.RoleOwner); err != nil {
			return err
		}
		if err := s.events.Publish(ctx, room.NewTransferred(r, user, next.User, s.now())); err != nil {
			return err
		}
		view, err = s.repo.View(ctx, tenant, user, id)
		return err
	})
	return view, err
}

// Join enters an open room.
func (s *Service) Join(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID) (room.View, error) {
	var view room.View
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		r, err := s.repo.Lock(ctx, tenant, id)
		if err != nil {
			return err
		}
		// A private room is NotFound here for anyone who is not in it.
		if view, err = s.repo.View(ctx, tenant, user, id); err != nil || view.Role != "" {
			return err
		}
		if r.JoinPolicy != room.JoinOpen {
			return errx.Forbidden("this room is by invitation: ask someone who manages it to add you")
		}
		m := s.person(r, user, tenant, room.RoleMember, user)
		if err := s.repo.AddMember(ctx, m); err != nil {
			return err
		}
		if err := s.events.Publish(ctx, room.NewMemberAdded(r, m)); err != nil {
			return err
		}
		view, err = s.repo.View(ctx, tenant, user, id)
		return err
	})
	return view, err
}

// Leave takes user and their agents out.
func (s *Service) Leave(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		r, me, err := s.enter(ctx, tenant, user, id)
		if err != nil {
			return err
		}
		return s.remove(ctx, r, me, user)
	})
}

// AddPerson adds someone of the team.
func (s *Service) AddPerson(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, input room.AddPerson) (room.Profile, error) {
	if err := input.Validate(); err != nil {
		return room.Profile{}, err
	}
	role := input.Role
	if role == "" {
		role = room.RoleMember
	}
	var added room.Member
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		r, _, err := s.authorize(ctx, tenant, user, id, room.ActionManage)
		if err != nil {
			return err
		}
		p, err := s.people.Get(ctx, tenant, input.User)
		if err != nil {
			return err
		}
		added = s.person(r, p.User, p.Tenant, role, user)
		return s.add(ctx, r, &added)
	})
	if err != nil {
		return room.Profile{}, err
	}
	return s.profile(ctx, tenant, added)
}

// AddAgent brings one of user's own agents.
func (s *Service) AddAgent(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, input room.AddAgent) (room.Profile, error) {
	if err := input.Validate(); err != nil {
		return room.Profile{}, err
	}
	role := input.Role
	if role == "" {
		role = room.RoleMember
	}
	var added room.Member
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		r, me, err := s.authorize(ctx, tenant, user, id, room.ActionAddAgents)
		if err != nil {
			return err
		}
		w, err := s.workspaces.Get(ctx, tenant, user, input.Workspace) // NotFound for someone else's
		if err != nil {
			return err
		}
		added = room.Member{
			ID: identity.NewMemberID(), Tenant: r.Tenant, Room: r.ID, Kind: room.KindAgent, MemberTenant: me.MemberTenant,
			User: user, Workspace: w.ID, Role: role, AddedBy: user, JoinedAt: s.now(),
		}
		return s.add(ctx, r, &added)
	})
	if err != nil {
		return room.Profile{}, err
	}
	return s.profile(ctx, tenant, added)
}

// add stores m, publishes it and reads it back.
func (s *Service) add(ctx context.Context, r room.Room, m *room.Member) error {
	if err := s.repo.AddMember(ctx, *m); err != nil {
		return err
	}
	if err := s.events.Publish(ctx, room.NewMemberAdded(r, *m)); err != nil {
		return err
	}
	stored, err := s.repo.FindMember(ctx, r.Tenant, r.ID, m.ID)
	*m = stored
	return err
}

// ChangeRole changes the role of anyone but the owner.
func (s *Service) ChangeRole(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, member identity.MemberID, input room.ChangeRole) (room.Profile, error) {
	if err := input.Validate(); err != nil {
		return room.Profile{}, err
	}
	var m room.Member
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		r, _, err := s.authorize(ctx, tenant, user, id, room.ActionManage)
		if err != nil {
			return err
		}
		if m, err = s.repo.FindMember(ctx, tenant, id, member); err != nil {
			return err
		}
		if m.Role == room.RoleOwner {
			return errx.Conflict("the owner's role changes only by transferring the room")
		}
		if m.Kind == room.KindAgent {
			if err := room.ValidateAgentRole(input.Role); err != nil {
				return err
			}
		}
		if m.Role == input.Role {
			return nil
		}
		if err := s.repo.UpdateRole(ctx, tenant, m.ID, input.Role); err != nil {
			return err
		}
		if err := s.events.Publish(ctx, room.NewMemberRoleChanged(r, m, input.Role, user, s.now())); err != nil {
			return err
		}
		m.Role = input.Role
		return nil
	})
	if err != nil {
		return room.Profile{}, err
	}
	return s.profile(ctx, tenant, m)
}

// RemoveMember removes a person with their agents, or one agent.
func (s *Service) RemoveMember(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, member identity.MemberID) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		r, me, err := s.enter(ctx, tenant, user, id)
		if err != nil {
			return err
		}
		m, err := s.repo.FindMember(ctx, tenant, id, member)
		if err != nil {
			return err
		}
		if m.User != user && !me.Role.Can(room.ActionManage) {
			return errx.Forbidden("your role in this room does not allow it")
		}
		return s.remove(ctx, r, m, user)
	})
}

// remove takes m out, with their agents when m is a person.
func (s *Service) remove(ctx context.Context, r room.Room, m room.Member, by identity.UserID) error {
	if m.Role == room.RoleOwner {
		return errx.Conflict("the owner must transfer the room before leaving it")
	}
	gone := []room.Member{m}
	if m.Kind == room.KindPerson {
		agents, err := s.repo.AgentsOf(ctx, r.Tenant, r.ID, m.User)
		if err != nil {
			return err
		}
		gone = append(agents, m)
	}
	at := s.now()
	for _, x := range gone {
		if err := s.repo.RemoveMember(ctx, r.Tenant, x.ID); err != nil {
			return err
		}
		if err := s.events.Publish(ctx, room.NewMemberRemoved(r, x, by, at)); err != nil {
			return err
		}
	}
	return nil
}

// Get returns a room user can see.
func (s *Service) Get(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID) (room.View, error) {
	return s.repo.View(ctx, tenant, user, id)
}

// List returns the rooms user can see, by slug.
func (s *Service) List(ctx context.Context, tenant identity.TenantID, user identity.UserID, filter room.Filter, page query.Pagination) (query.Paginated[room.View], error) {
	return s.repo.List(ctx, tenant, user, filter, page.Normalize())
}

// Members returns who is in a room user can see.
func (s *Service) Members(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, page query.Pagination) (query.Paginated[room.Profile], error) {
	if _, err := s.repo.View(ctx, tenant, user, id); err != nil {
		return query.Paginated[room.Profile]{}, err
	}
	res, err := s.repo.Members(ctx, tenant, id, page.Normalize())
	if err != nil {
		return query.Paginated[room.Profile]{}, err
	}
	profiles, err := s.profiles(ctx, tenant, res.Items)
	return query.Paginated[room.Profile]{Items: profiles, Page: res.Page}, err
}

func (s *Service) profile(ctx context.Context, tenant identity.TenantID, m room.Member) (room.Profile, error) {
	out, err := s.profiles(ctx, tenant, []room.Member{m})
	if err != nil {
		return room.Profile{}, err
	}
	return out[0], nil
}

// profiles puts names to the members, keeping their order.
func (s *Service) profiles(ctx context.Context, tenant identity.TenantID, members []room.Member) ([]room.Profile, error) {
	var users []identity.UserID
	var ids []identity.WorkspaceID
	for _, m := range members {
		users = append(users, m.User)
		if m.Kind == room.KindAgent {
			ids = append(ids, m.Workspace)
		}
	}
	people, err := s.people.GetMany(ctx, tenant, users)
	if err != nil {
		return nil, err
	}
	workspaces, err := s.workspaces.GetMany(ctx, tenant, ids)
	if err != nil {
		return nil, err
	}
	personOf := map[identity.UserID]person.Person{}
	for _, p := range people {
		personOf[p.User] = p
	}
	agentOf := map[identity.WorkspaceID]workspace.Workspace{}
	for _, w := range workspaces {
		agentOf[w.ID] = w
	}
	out := make([]room.Profile, 0, len(members))
	for _, m := range members {
		p := personOf[m.User]
		profile := room.Profile{Member: m, Handle: p.Handle, Name: p.Name}
		if m.Kind == room.KindAgent {
			w := agentOf[m.Workspace]
			profile.Handle, profile.Name = p.Handle+"/"+w.Handle, w.Name
		}
		out = append(out, profile)
	}
	return out, nil
}
