// Package roomsvc implements room.Commands and room.Queries.
package roomsvc

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/platform"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

// Deps are what the service needs. People and Workspaces say who can be added
// and how members are called.
type Deps struct {
	Repository  room.Repository
	People      person.Queries
	Workspaces  workspace.Queries
	Team        team.Queries
	Guests      team.Guests
	Invitations team.Invitations
	Plans       platform.Plans
	Tx          txn.Runner
	Events      event.Publisher
}

// Service orchestrates room use cases.
type Service struct {
	repo        room.Repository
	people      person.Queries
	workspaces  workspace.Queries
	team        team.Queries
	guests      team.Guests
	invitations team.Invitations
	plans       platform.Plans
	tx          txn.Runner
	events      event.Publisher
	now         func() time.Time
}

var (
	_ room.Commands      = (*Service)(nil)
	_ room.Queries       = (*Service)(nil)
	_ room.AgentCommands = (*Service)(nil)
)

// New builds the service.
func New(d Deps) *Service {
	return &Service{
		repo: d.Repository, people: d.People, workspaces: d.Workspaces, team: d.Team, guests: d.Guests, invitations: d.Invitations,
		plans: d.Plans, tx: d.Tx, events: d.Events,
		now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
	}
}

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

func isNotFound(err error) bool { return isType(err, errx.TypeNotFound) }
func isConflict(err error) bool { return isType(err, errx.TypeConflict) }

func isType(err error, typ errx.Type) bool {
	var ex *errx.Error
	return errors.As(err, &ex) && ex.Type == typ
}

// enter locks the room and returns it with user's membership. Someone outside
// gets NotFound for a private room, and Forbidden for one they can see.
func (s *Service) enter(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID) (room.Room, room.Member, error) {
	r, err := s.repo.Lock(ctx, tenant, id)
	if err != nil {
		return room.Room{}, room.Member{}, err
	}
	me, err := s.repo.FindPerson(ctx, tenant, id, user)
	if err != nil {
		return room.Room{}, room.Member{}, s.outside(ctx, r, user, err)
	}
	return r, me, nil
}

// authorize is enter for a member whose role allows the action.
func (s *Service) authorize(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, action room.Action) (room.Room, room.Member, error) {
	r, me, err := s.enter(ctx, tenant, user, id)
	if err != nil {
		return r, me, err
	}
	role, err := s.rank(ctx, tenant, user, me.Role)
	if err == nil && !r.Can(role, action) {
		err = errx.Forbidden("your role in this conversation does not allow it")
	}
	return r, me, err
}

// Create makes user the owner of a new room.
func (s *Service) Create(ctx context.Context, tenant identity.TenantID, user identity.UserID, input room.Settings) (room.View, error) {
	if err := input.Validate(); err != nil {
		return room.View{}, err
	}
	if guest, err := s.guests.IsGuest(ctx, tenant, user); err != nil {
		return room.View{}, err
	} else if guest {
		return room.View{}, errx.Forbidden("a guest of the server cannot create channels")
	}
	if may, err := s.MayCreate(ctx, tenant, user); err != nil {
		return room.View{}, err
	} else if !may {
		return room.View{}, errx.Forbidden("this server does not let you create channels; ask an administrator")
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
			r.Default = r.Default && r.Visibility != room.VisibilityPrivate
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
		return s.drop(ctx, r, user)
	})
}

// drop deletes r, already locked, on behalf of by.
func (s *Service) drop(ctx context.Context, r room.Room, by identity.UserID) error {
	withdrawn, err := s.repo.IssuedFor(ctx, r.Tenant, r.ID)
	if err != nil {
		return err
	}
	members, err := s.repo.MembersOf(ctx, r.Tenant, []identity.RoomID{r.ID})
	if err != nil {
		return err
	}
	people := []identity.UserID{}
	for _, m := range members {
		if m.Kind == room.KindPerson {
			people = append(people, m.User)
		}
	}
	if err := s.repo.Delete(ctx, r.Tenant, r.ID); err != nil {
		return err
	}
	return s.events.Publish(ctx, room.NewDeleted(r, by, withdrawn, people, s.now()))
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
			return errx.Validation("the new owner must be another person of the channel").WithDetail("field", "member_id")
		}
		if err := s.mayManage(ctx, tenant, next.User, room.RoleOwner); err != nil {
			return err
		}
		if err := s.handOver(ctx, r, me, next, user); err != nil {
			return err
		}
		view, err = s.repo.View(ctx, tenant, user, id)
		return err
	})
	return view, err
}

// handOver makes next the owner of r, already locked. The owner stays as admin.
func (s *Service) handOver(ctx context.Context, r room.Room, owner, next room.Member, by identity.UserID) error {
	// In this order: a room never has two owners.
	if err := s.repo.UpdateRole(ctx, r.Tenant, owner.ID, room.RoleAdmin); err != nil {
		return err
	}
	if err := s.repo.UpdateRole(ctx, r.Tenant, next.ID, room.RoleOwner); err != nil {
		return err
	}
	return s.events.Publish(ctx, room.NewTransferred(r, owner.User, next.User, by, s.now()))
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
		if view, err = s.view(ctx, tenant, user, id); err != nil || view.Role != "" {
			return err
		}
		if r.JoinPolicy != room.JoinOpen {
			return errx.Forbidden("this channel is by invitation: ask someone who manages it to add you")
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
		p, err := s.here(ctx, tenant, input.User)
		if err != nil {
			return err
		}
		if err := s.mayManage(ctx, tenant, p.User, role); err != nil {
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
			return errx.Conflict("the owner's role changes only by transferring the channel")
		}
		if m.Kind == room.KindAgent {
			if err := room.ValidateAgentRole(input.Role); err != nil {
				return err
			}
		} else if err := s.mayManage(ctx, tenant, m.User, input.Role); err != nil {
			return err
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

// ChangeHears changes what reaches one of user's own agents.
func (s *Service) ChangeHears(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, member identity.MemberID, input room.ChangeHears) (room.Profile, error) {
	if err := input.Validate(); err != nil {
		return room.Profile{}, err
	}
	var m room.Member
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		r, _, err := s.enter(ctx, tenant, user, id)
		if err != nil {
			return err
		}
		if m, err = s.repo.FindMember(ctx, tenant, id, member); err != nil {
			return err
		}
		switch {
		case m.Kind != room.KindAgent:
			return errx.Validation("only an agent has a rule about what reaches it")
		case m.User != user:
			return errx.Forbidden("only the owner of an agent decides what reaches it")
		case r.Kind == room.KindDM:
			return errx.Conflict("everything in a direct message reaches its agents")
		case m.Hears == input.Hears:
			return nil
		}
		if err := s.repo.UpdateHears(ctx, tenant, m.ID, input.Hears); err != nil {
			return err
		}
		if err := s.events.Publish(ctx, room.NewAgentHearsChanged(r, m, input.Hears, s.now())); err != nil {
			return err
		}
		m.Hears = input.Hears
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
		if m.User != user {
			role, err := s.rank(ctx, tenant, user, me.Role)
			if err != nil {
				return err
			}
			if !r.Can(role, room.ActionManage) {
				return errx.Forbidden("your role in this conversation does not allow it")
			}
		}
		return s.remove(ctx, r, m, user)
	})
}

// remove takes m out, with their agents when m is a person.
func (s *Service) remove(ctx context.Context, r room.Room, m room.Member, by identity.UserID) error {
	if r.Kind == room.KindDM {
		return errx.Conflict("nobody can leave a direct message")
	}
	if m.Role == room.RoleOwner {
		return errx.Conflict("the owner must transfer the channel before leaving it")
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
	v, err := s.view(ctx, tenant, user, id)
	if err != nil {
		return room.View{}, err
	}
	guests, err := s.guests.Guests(ctx, tenant)
	if err != nil {
		return room.View{}, err
	}
	if v.Kind == room.KindRoom && len(guests) > 0 {
		inside, err := s.repo.PeopleIn(ctx, tenant, id, guests)
		if err != nil {
			return room.View{}, err
		}
		v.Guests = len(inside)
	}
	views := []room.View{v}
	err = s.fillWith(ctx, tenant, user, views)
	return views[0], err
}

// List returns the rooms user can see, by slug, or their direct messages.
func (s *Service) List(ctx context.Context, tenant identity.TenantID, user identity.UserID, filter room.Filter, page query.Pagination) (query.Paginated[room.View], error) {
	page = page.Normalize()
	guest, err := s.guests.IsGuest(ctx, tenant, user)
	if err != nil {
		return query.Paginated[room.View]{}, err
	}
	if guest {
		if filter.Joined != nil && !*filter.Joined {
			return query.Paginated[room.View]{Items: []room.View{}, Page: query.Page{Limit: page.Limit, Offset: page.Offset}}, nil
		}
		joined := true
		filter.Joined = &joined
	}
	res, err := s.repo.List(ctx, tenant, user, filter, page)
	if err != nil {
		return res, err
	}
	if guest {
		for i := range res.Items {
			if res.Items[i].Role, err = s.rank(ctx, tenant, user, res.Items[i].Role); err != nil {
				return res, err
			}
		}
	}
	return res, s.fillWith(ctx, tenant, user, res.Items)
}

// fillWith sets who else is in each direct message.
func (s *Service) fillWith(ctx context.Context, tenant identity.TenantID, user identity.UserID, views []room.View) error {
	at := map[identity.RoomID]int{}
	var ids []identity.RoomID
	for i, v := range views {
		if v.Kind == room.KindDM {
			at[v.ID] = i
			ids = append(ids, v.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	members, err := s.repo.MembersOf(ctx, tenant, ids)
	if err != nil {
		return err
	}
	profiles, err := s.profiles(ctx, tenant, members)
	if err != nil {
		return err
	}
	me := room.Participant{User: user}
	for _, p := range profiles {
		if p.Participant() != me {
			views[at[p.Room]].With = append(views[at[p.Room]].With, p)
		}
	}
	return nil
}

// Access returns who's place in a room.
func (s *Service) Access(ctx context.Context, tenant identity.TenantID, who room.Participant, id identity.RoomID) (room.Access, error) {
	r, err := s.repo.Find(ctx, tenant, id)
	if err != nil {
		return room.Access{}, err
	}
	var m room.Member
	if who.Workspace.IsZero() {
		m, err = s.repo.FindPerson(ctx, tenant, id, who.User)
	} else if m, err = s.repo.FindAgent(ctx, tenant, id, who.Workspace); err == nil && m.User != who.User {
		err = errx.NotFound("member not found")
	}
	if err != nil {
		return room.Access{}, s.outside(ctx, r, who.User, err)
	}
	if who.Workspace.IsZero() {
		if m.Role, err = s.rank(ctx, tenant, who.User, m.Role); err != nil {
			return room.Access{}, err
		}
	}
	return room.Access{Room: r, Member: m}, nil
}

// Joined returns user's own membership of every room they are in.
func (s *Service) Joined(ctx context.Context, tenant identity.TenantID, user identity.UserID) ([]room.Member, error) {
	return s.repo.MembershipsOf(ctx, tenant, user)
}

// JoinedAgent returns the rooms an agent is in, as its owner's agent.
func (s *Service) JoinedAgent(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID) ([]room.Member, error) {
	all, err := s.repo.MembershipsOfAgent(ctx, tenant, workspace)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(m room.Member) bool { return m.User != owner }), nil
}

// GetMany returns rooms for another domain, whoever is in them.
func (s *Service) GetMany(ctx context.Context, tenant identity.TenantID, ids []identity.RoomID) ([]room.Room, error) {
	return s.repo.FindMany(ctx, tenant, ids)
}

// Everyone returns every member of a room.
func (s *Service) Everyone(ctx context.Context, tenant identity.TenantID, id identity.RoomID) ([]room.Profile, error) {
	members, err := s.repo.MembersOf(ctx, tenant, []identity.RoomID{id})
	if err != nil {
		return nil, err
	}
	return s.profiles(ctx, tenant, members)
}

// OnlyOwner reports whether only the owner of agent reads a room.
func (s *Service) OnlyOwner(ctx context.Context, tenant identity.TenantID, agent room.Participant, id identity.RoomID) (bool, error) {
	r, err := s.repo.Find(ctx, tenant, id)
	if err != nil || r.Kind == room.KindRoom && r.Visibility != room.VisibilityPrivate {
		return false, err
	}
	members, err := s.repo.MembersOf(ctx, tenant, []identity.RoomID{id})
	if err != nil {
		return false, err
	}
	return !slices.ContainsFunc(members, func(m room.Member) bool { return m.User != agent.User }), nil
}

// PeopleIn returns the ones among users who are in the room.
func (s *Service) PeopleIn(ctx context.Context, tenant identity.TenantID, id identity.RoomID, users []identity.UserID) ([]identity.UserID, error) {
	return s.repo.PeopleIn(ctx, tenant, id, users)
}

// Members returns who is in a room user can see.
func (s *Service) Members(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, page query.Pagination) (query.Paginated[room.Profile], error) {
	if _, err := s.view(ctx, tenant, user, id); err != nil {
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
	who := make([]room.Participant, len(members))
	for i, m := range members {
		who[i] = m.Participant()
	}
	names, err := s.Names(ctx, tenant, who)
	if err != nil {
		return nil, err
	}
	out := make([]room.Profile, len(members))
	for i, m := range members {
		out[i] = room.Profile{Member: m, Named: names[who[i]]}
		if out[i].Guest && m.Role == room.RoleAdmin { // from before they were one
			out[i].Role = room.RoleMember
		}
	}
	return out, nil
}

// Names returns how participants are called.
func (s *Service) Names(ctx context.Context, tenant identity.TenantID, who []room.Participant) (map[room.Participant]room.Named, error) {
	var users []identity.UserID
	var ids []identity.WorkspaceID
	for _, w := range who {
		users = append(users, w.User)
		if !w.Workspace.IsZero() {
			ids = append(ids, w.Workspace)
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
	guests, err := s.guests.Guests(ctx, tenant)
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
	out := make(map[room.Participant]room.Named, len(who))
	for _, w := range who {
		p, guest := personOf[w.User], slices.Contains(guests, w.User)
		out[w] = room.Named{Handle: p.Handle, Name: p.Name, Guest: guest}
		if !w.Workspace.IsZero() {
			agent := agentOf[w.Workspace]
			out[w] = room.Named{Handle: agent.Address(p.Handle), Name: agent.Name, Deleted: agent.Deleted(), Bot: agent.Bot, Guest: guest}
		}
	}
	return out, nil
}
