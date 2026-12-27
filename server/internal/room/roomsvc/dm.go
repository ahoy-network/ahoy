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
	key := input.Key(user)
	r, err := s.repo.FindDM(ctx, tenant, key)
	if isNotFound(err) {
		r, err = s.createDM(ctx, tenant, user, key, input)
		if isConflict(err) { // the other side opened it at the same time
			r, err = s.repo.FindDM(ctx, tenant, key)
		}
	}
	if err != nil {
		return room.View{}, err
	}
	return s.Get(ctx, tenant, user, r.ID)
}

func (s *Service) createDM(ctx context.Context, tenant identity.TenantID, user identity.UserID, key string, input room.OpenDM) (room.Room, error) {
	r := room.NewDM(tenant, key, s.now())
	others, err := s.otherSide(ctx, r, user, input)
	if err != nil {
		return r, err
	}
	return r, s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Create(ctx, r); err != nil {
			return err
		}
		if err := s.repo.AddMember(ctx, s.person(r, user, tenant, room.RoleMember, user)); err != nil {
			return err
		}
		if err := s.events.Publish(ctx, room.NewCreated(r, user)); err != nil {
			return err
		}
		for _, m := range others {
			if err := s.repo.AddMember(ctx, m); err != nil {
				return err
			}
			if err := s.events.Publish(ctx, room.NewMemberAdded(r, m)); err != nil {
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
		p, err := s.people.Get(ctx, r.Tenant, input.User)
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
		return nil, errx.NotFound("workspace not found")
	}
	if err != nil {
		return nil, err
	}
	agent.User, agent.MemberTenant = known.User, known.MemberTenant
	return []room.Member{s.person(r, known.User, known.MemberTenant, room.RoleMember, user), agent}, nil
}
