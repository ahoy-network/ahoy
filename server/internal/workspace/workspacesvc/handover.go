package workspacesvc

import (
	"context"
	"slices"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

// HandOver gives a bot of owner to another person of the team. A guest gives
// theirs to nobody: the answer would tell them who else is in the team.
func (s *Service) HandOver(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID, to identity.UserID) error {
	standing, err := s.team.Standing(ctx, tenant, owner)
	if err != nil {
		return err
	}
	if standing.Guest() {
		return errx.Forbidden("a guest cannot hand over their agents")
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		w, err := s.repo.Lock(ctx, tenant, owner, id)
		if err != nil {
			return err
		}
		return s.give(ctx, w, to, owner)
	})
}

// Ownerless returns the bots whose owner is no longer in the team, by handle.
func (s *Service) Ownerless(ctx context.Context, tenant identity.TenantID, admin identity.UserID) ([]workspace.Workspace, error) {
	active, err := s.active(ctx, tenant, admin)
	if err != nil {
		return nil, err
	}
	return s.repo.ListBotsExcept(ctx, tenant, active)
}

// HandOverOwnerless gives a bot whose owner left the team to a person who is
// in it. A bot of someone who is still in the team is NotFound.
func (s *Service) HandOverOwnerless(ctx context.Context, tenant identity.TenantID, admin identity.UserID, id identity.WorkspaceID, to identity.UserID) error {
	active, err := s.active(ctx, tenant, admin)
	if err != nil {
		return err
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		found, err := s.repo.FindMany(ctx, tenant, []identity.WorkspaceID{id})
		if err != nil {
			return err
		}
		if len(found) != 1 || found[0].Deleted() || slices.Contains(active, found[0].Owner) {
			return errx.NotFound("workspace not found")
		}
		w, err := s.repo.Lock(ctx, tenant, found[0].Owner, id)
		if err != nil {
			return err
		}
		return s.give(ctx, w, to, admin)
	})
}

// active returns who is in the team, for an administrator who still is.
func (s *Service) active(ctx context.Context, tenant identity.TenantID, admin identity.UserID) ([]identity.UserID, error) {
	users, err := s.team.Active(ctx, tenant)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(users, admin) {
		return nil, errx.Forbidden("you are no longer in the team")
	}
	return users, nil
}

// give hands the locked workspace w over to someone in the team, as by.
func (s *Service) give(ctx context.Context, w workspace.Workspace, to, by identity.UserID) error {
	switch {
	case !w.Bot:
		return errx.Business("only a bot can be handed over")
	case to.IsZero():
		return errx.Validation("choose who will be in charge").WithDetail("field", "user_id")
	case to == w.Owner:
		return errx.Validation("this person is already in charge of it").WithDetail("field", "user_id")
	}
	// An error means "unknown": it refuses, as for someone who is not in.
	standing, err := s.team.Standing(ctx, w.Tenant, to)
	if err != nil {
		return err
	}
	if !standing.Active {
		return errx.Validation("that person is not in this server").WithDetail("field", "user_id")
	}
	at := s.now()
	if err := s.repo.SetOwner(ctx, w, to, at); err != nil {
		return err
	}
	return s.events.Publish(ctx, workspace.NewHandedOver(w, to, by, at))
}
