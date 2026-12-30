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

// Bots returns every bot of the team, by handle.
func (s *Service) Bots(ctx context.Context, tenant identity.TenantID, admin identity.UserID) ([]workspace.Listed, error) {
	active, err := s.active(ctx, tenant, admin)
	if err != nil {
		return nil, err
	}
	bots, err := s.repo.ListBots(ctx, tenant)
	if err != nil {
		return nil, err
	}
	out := make([]workspace.Listed, len(bots))
	for i, w := range bots {
		out[i] = workspace.Listed{Workspace: w, Ownerless: !slices.Contains(active, w.Owner)}
	}
	return out, nil
}

// BotByHandle returns the bot the team calls handle.
func (s *Service) BotByHandle(ctx context.Context, tenant identity.TenantID, handle string) (workspace.Workspace, error) {
	return s.repo.FindBot(ctx, tenant, handle)
}

// Reassign gives a bot of anyone to a person of the team.
func (s *Service) Reassign(ctx context.Context, tenant identity.TenantID, admin identity.UserID, id identity.WorkspaceID, to identity.UserID) error {
	return s.administer(ctx, tenant, admin, id, func(ctx context.Context, w workspace.Workspace) error {
		return s.give(ctx, w, to, admin)
	})
}

// Remove deletes a bot of anyone.
func (s *Service) Remove(ctx context.Context, tenant identity.TenantID, admin identity.UserID, id identity.WorkspaceID) error {
	return s.administer(ctx, tenant, admin, id, func(ctx context.Context, w workspace.Workspace) error {
		return s.erase(ctx, w, admin)
	})
}

// administer does something, for an administrator, to a bot of the team that it
// holds. An agent of a person is NotFound, as one that does not exist.
func (s *Service) administer(ctx context.Context, tenant identity.TenantID, admin identity.UserID, id identity.WorkspaceID, do func(context.Context, workspace.Workspace) error) error {
	if _, err := s.active(ctx, tenant, admin); err != nil {
		return err
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		found, err := s.repo.FindMany(ctx, tenant, []identity.WorkspaceID{id})
		if err != nil {
			return err
		}
		if len(found) != 1 || !found[0].Bot || found[0].Deleted() {
			return errx.NotFound("workspace not found")
		}
		w, err := s.repo.Lock(ctx, tenant, found[0].Owner, id)
		if err != nil {
			return err
		}
		return do(ctx, w)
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
	at := s.after(w)
	if err := s.repo.SetOwner(ctx, w, to, at); err != nil {
		return err
	}
	return s.events.Publish(ctx, workspace.NewHandedOver(w, to, by, at))
}
