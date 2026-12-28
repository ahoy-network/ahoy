package roomsvc

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// ForgetAgent takes a deleted agent out of every room and direct message. A
// direct message where nobody but its owner was with it goes with it.
func (s *Service) ForgetAgent(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID) error {
	joined, err := s.repo.MembershipsOfAgent(ctx, tenant, workspace)
	if err != nil {
		return err
	}
	for _, m := range joined {
		if m.User != owner {
			continue
		}
		if err := s.forget(ctx, tenant, m.Room, owner, workspace); err != nil {
			return err
		}
	}
	return nil
}

// forget takes the agent out of one room, as it is under the room's lock.
func (s *Service) forget(ctx context.Context, tenant identity.TenantID, id identity.RoomID, owner identity.UserID, workspace identity.WorkspaceID) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		r, err := s.repo.Lock(ctx, tenant, id)
		if isNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		agent, err := s.repo.FindAgent(ctx, tenant, id, workspace)
		if isNotFound(err) {
			return nil // it already left
		}
		if err != nil {
			return err
		}
		if r.Kind == room.KindDM {
			members, err := s.repo.MembersOf(ctx, tenant, []identity.RoomID{id})
			if err != nil {
				return err
			}
			alone := true
			for _, m := range members {
				if m.Workspace != workspace && (m.Kind != room.KindPerson || m.User != owner) {
					alone = false
				}
			}
			if alone {
				return s.drop(ctx, r, owner)
			}
		}
		if err := s.repo.RemoveMember(ctx, tenant, agent.ID); err != nil {
			return err
		}
		return s.events.Publish(ctx, room.NewMemberRemoved(r, agent, owner, s.now()))
	})
}
