package roomsvc

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// Trust says whether one of user's own agents writes in a room without them
// reviewing it.
func (s *Service) Trust(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, workspace identity.WorkspaceID, on bool) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		r, _, err := s.enter(ctx, tenant, user, id)
		if err != nil {
			return err
		}
		m, err := s.repo.FindAgent(ctx, tenant, id, workspace)
		if err != nil {
			return err
		}
		if m.User != user {
			return errx.Forbidden("only the owner of an agent decides what it writes without asking")
		}
		if m.Trusted == on {
			return nil
		}
		if err := s.repo.UpdateTrusted(ctx, tenant, m.ID, on); err != nil {
			return err
		}
		return s.events.Publish(ctx, room.NewAgentTrustChanged(r, m, on, s.now()))
	})
}

// Trusting returns the rooms where one of user's own agents writes without them
// reviewing it.
func (s *Service) Trusting(ctx context.Context, tenant identity.TenantID, user identity.UserID, workspace identity.WorkspaceID) ([]room.View, error) {
	joined, err := s.JoinedAgent(ctx, tenant, user, workspace)
	if err != nil {
		return nil, err
	}
	out := []room.View{}
	for _, m := range joined {
		if !m.Trusted {
			continue
		}
		v, err := s.repo.View(ctx, tenant, user, m.Room)
		if isNotFound(err) {
			continue // it was deleted meanwhile
		}
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, s.fillWith(ctx, tenant, user, out)
}
