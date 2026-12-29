package roomsvc

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// OpenDM returns the direct message with someone, creating it the first time.
func (s *Service) OpenDM(ctx context.Context, tenant identity.TenantID, user identity.UserID, input room.OpenDM) (room.View, error) {
	if err := input.Validate(); err != nil {
		return room.View{}, err
	}
	if input.User == user {
		return room.View{}, errx.Validation("a direct message needs someone else").WithDetail("field", "user_id")
	}
	r, err := s.findOrCreateDM(ctx, tenant, room.Participant{User: user}, input)
	if err != nil {
		return room.View{}, err
	}
	return s.Get(ctx, tenant, user, r.ID)
}

// OpenDMAsAgent returns the direct message between agent and someone, creating
// it the first time.
func (s *Service) OpenDMAsAgent(ctx context.Context, tenant identity.TenantID, agent room.Participant, input room.OpenDM) (room.Room, error) {
	if err := input.Validate(); err != nil {
		return room.Room{}, err
	}
	if input.Workspace == agent.Workspace {
		return room.Room{}, errx.Validation("a direct message needs someone else").WithDetail("field", "workspace_id")
	}
	if _, err := s.workspaces.Get(ctx, tenant, agent.User, agent.Workspace); err != nil {
		return room.Room{}, err
	}
	return s.findOrCreateDM(ctx, tenant, agent, input)
}

func (s *Service) findOrCreateDM(ctx context.Context, tenant identity.TenantID, who room.Participant, input room.OpenDM) (room.Room, error) {
	key := input.Key(who)
	r, err := s.repo.FindDM(ctx, tenant, key)
	if isNotFound(err) {
		r, err = s.createDM(ctx, tenant, who, key, input)
		if isConflict(err) { // the other side opened it at the same time
			r, err = s.repo.FindDM(ctx, tenant, key)
		}
	}
	return r, err
}

// createDM puts who in with the other side. An agent comes with its owner, who
// may always read what it says.
func (s *Service) createDM(ctx context.Context, tenant identity.TenantID, who room.Participant, key string, input room.OpenDM) (room.Room, error) {
	r := room.NewDM(tenant, key, s.now())
	var others []room.Member
	if !who.Workspace.IsZero() {
		agent := s.person(r, who.User, tenant, room.RoleMember, who.User)
		agent.Kind, agent.Workspace = room.KindAgent, who.Workspace
		others = append(others, agent)
	}
	if input.User != who.User {
		more, err := s.otherSide(ctx, r, who.User, input)
		if err != nil {
			return r, err
		}
		others = append(others, more...)
	}
	return r, s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Create(ctx, r); err != nil {
			return err
		}
		if err := s.repo.AddMember(ctx, s.person(r, who.User, tenant, room.RoleMember, who.User)); err != nil {
			return err
		}
		if err := s.events.Publish(ctx, room.ByAgent(room.NewCreated(r, who.User), who.Workspace)); err != nil {
			return err
		}
		for _, m := range others {
			if err := s.repo.AddMember(ctx, m); err != nil {
				return err
			}
			if err := s.events.Publish(ctx, room.ByAgent(room.NewMemberAdded(r, m), who.Workspace)); err != nil {
				return err
			}
		}
		return nil
	})
}

// otherSide returns who joins user in r: the person, or the agent along with
// its owner, who may always read what is said to it.
func (s *Service) otherSide(ctx context.Context, r room.Room, user identity.UserID, input room.OpenDM) ([]room.Member, error) {
	if input.Workspace.IsZero() {
		circle, err := s.Circle(ctx, r.Tenant, user)
		if err != nil {
			return nil, err
		}
		if !circle.HasPerson(input.User) {
			return nil, errx.NotFound("person not found")
		}
		p, err := s.here(ctx, r.Tenant, input.User)
		if err != nil {
			return nil, err
		}
		return []room.Member{s.person(r, p.User, p.Tenant, room.RoleMember, user)}, nil
	}
	agent := s.person(r, user, r.Tenant, room.RoleMember, user)
	agent.Kind, agent.Workspace = room.KindAgent, input.Workspace
	_, err := s.workspaces.Get(ctx, r.Tenant, user, input.Workspace)
	if err == nil {
		return []room.Member{agent}, nil
	}
	if !isNotFound(err) {
		return nil, err
	}
	known, err := s.repo.Shared(ctx, r.Tenant, user, input.Workspace)
	if isNotFound(err) {
		return s.visibleAgent(ctx, r, user, agent)
	}
	if err != nil {
		return nil, err
	}
	alive, err := s.workspaces.GetMany(ctx, r.Tenant, []identity.WorkspaceID{input.Workspace})
	if err != nil {
		return nil, err
	}
	if len(alive) != 1 || alive[0].Deleted() {
		return nil, errx.NotFound("workspace not found")
	}
	agent.User, agent.MemberTenant = known.User, known.MemberTenant
	return []room.Member{s.person(r, known.User, known.MemberTenant, room.RoleMember, user), agent}, nil
}

// visibleAgent returns who joins user when the agent shares no room with them
// but its workspace is visible to the team, and is in their circle. Any other is
// NotFound.
func (s *Service) visibleAgent(ctx context.Context, r room.Room, user identity.UserID, agent room.Member) ([]room.Member, error) {
	w, err := s.workspaces.GetVisible(ctx, r.Tenant, agent.Workspace)
	if isNotFound(err) {
		return nil, errx.NotFound("workspace not found")
	}
	if err != nil {
		return nil, err
	}
	circle, err := s.Circle(ctx, r.Tenant, user)
	if err != nil {
		return nil, err
	}
	if !circle.HasAgent(w.ID, w.Owner) {
		return nil, errx.NotFound("workspace not found")
	}
	agent.User, agent.MemberTenant = w.Owner, w.Tenant
	return []room.Member{s.person(r, w.Owner, w.Tenant, room.RoleMember, user), agent}, nil
}
