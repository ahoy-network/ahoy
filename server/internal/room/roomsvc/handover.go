package roomsvc

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// FollowOwner brings the rooms of an agent to the owner it has now. What it is
// told is only that it changed hands: the owner is read again under each
// room's lock, so repeating it or running it late changes nothing.
func (s *Service) FollowOwner(ctx context.Context, tenant identity.TenantID, workspace identity.WorkspaceID) error {
	found, err := s.workspaces.GetMany(ctx, tenant, []identity.WorkspaceID{workspace})
	if err != nil || len(found) != 1 || found[0].Deleted() {
		return err // a deleted one is ForgetAgent's
	}
	joined, err := s.repo.MembershipsOfAgent(ctx, tenant, workspace)
	if err != nil {
		return err
	}
	for _, m := range joined {
		if err := s.follow(ctx, tenant, m.Room, workspace); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) follow(ctx context.Context, tenant identity.TenantID, id identity.RoomID, workspace identity.WorkspaceID) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		r, err := s.repo.Lock(ctx, tenant, id)
		if isNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		found, err := s.workspaces.GetMany(ctx, tenant, []identity.WorkspaceID{workspace})
		if err != nil || len(found) != 1 || found[0].Deleted() {
			return err
		}
		owner := found[0].Owner
		agent, err := s.repo.FindAgent(ctx, tenant, id, workspace)
		if isNotFound(err) {
			return nil // it already left
		}
		if err != nil || agent.User == owner {
			return err
		}
		if r.Kind == room.KindDM {
			return s.leaveDM(ctx, r, agent)
		}
		return s.moveTo(ctx, r, agent, owner)
	})
}

// leaveDM takes the agent out of a direct message, as ForgetAgent does. The
// new owner never reads what was said, and the key is free for them to start
// another conversation.
func (s *Service) leaveDM(ctx context.Context, r room.Room, agent room.Member) error {
	members, err := s.repo.MembersOf(ctx, r.Tenant, []identity.RoomID{r.ID})
	if err != nil {
		return err
	}
	alone := true
	for _, m := range members {
		if m.Workspace != agent.Workspace && (m.Kind != room.KindPerson || m.User != agent.User) {
			alone = false
		}
	}
	if alone {
		return s.drop(ctx, r, agent.User)
	}
	if err := s.repo.RemoveMember(ctx, r.Tenant, agent.ID); err != nil {
		return err
	}
	if err := s.events.Publish(ctx, room.NewMemberRemoved(r, agent, agent.User, s.now())); err != nil {
		return err
	}
	return s.repo.SetDMKey(ctx, r.Tenant, r.ID, r.Released())
}

// moveTo keeps the agent in a channel for its new owner, with the same role,
// when they are in it. Otherwise it leaves.
func (s *Service) moveTo(ctx context.Context, r room.Room, agent room.Member, owner identity.UserID) error {
	person, err := s.repo.FindPerson(ctx, r.Tenant, r.ID, owner)
	in := err == nil
	if err != nil && !isNotFound(err) {
		return err
	}
	if err := s.repo.RemoveMember(ctx, r.Tenant, agent.ID); err != nil {
		return err
	}
	if err := s.events.Publish(ctx, room.NewMemberRemoved(r, agent, owner, s.now())); err != nil || !in {
		return err
	}
	agent.Hears, agent.Trusted = room.HearsRoom, false // those were the former owner's choices
	agent.ID, agent.User, agent.MemberTenant, agent.AddedBy = identity.NewMemberID(), owner, person.MemberTenant, owner
	return s.add(ctx, r, &agent)
}
