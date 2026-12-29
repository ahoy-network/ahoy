package gatewaysvc

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/agentsession"
	"github.com/ahoy-network/ahoy/server/internal/gateway"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/live"
	"github.com/ahoy-network/ahoy/server/internal/permission"
)

// Report notes what the agent of a session is doing.
func (s *Service) Report(ctx context.Context, c gateway.Connection, state agentsession.State) error {
	if err := state.Validate(); err != nil {
		return err
	}
	a, ok, err := s.Speaker(ctx, c)
	if err != nil || !ok {
		return err
	}
	if err := s.require(ctx, a, permission.WorkspaceRead); err != nil {
		return err
	}
	at, changed, err := s.sessions.Report(ctx, c.Ref(), state)
	if isNotFound(err) {
		return nil
	}
	if err != nil || !changed {
		return err
	}
	w, err := s.workspaces.Get(ctx, at.Tenant, at.Owner, at.Workspace)
	if err != nil {
		return err
	}
	circle, err := s.rooms.Circle(ctx, at.Tenant, at.Owner)
	if err != nil {
		return err
	}
	n := live.Notice{Tenant: at.Tenant, Topic: live.TopicActivity}
	if !w.Visibility.VisibleToTeam() || !circle.Everyone {
		n.Users = []identity.UserID{at.Owner}
	}
	return s.notices.Announce(ctx, n)
}
