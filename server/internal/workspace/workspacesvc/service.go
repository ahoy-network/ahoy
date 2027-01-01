// Package workspacesvc implements workspace.Commands and workspace.Queries.
package workspacesvc

import (
	"context"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/platform"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

// Service orchestrates workspace use cases.
type Service struct {
	repo   workspace.Repository
	plans  platform.Plans
	tx     txn.Runner
	events event.Publisher
	team   team.Queries
	now    func() time.Time
}

var (
	_ workspace.Commands = (*Service)(nil)
	_ workspace.Queries  = (*Service)(nil)
)

// New builds the service. plans enforces quotas (no-op in community).
func New(repo workspace.Repository, plans platform.Plans, tx txn.Runner, events event.Publisher) *Service {
	return &Service{repo: repo, plans: plans, tx: tx, events: events, now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }}
}

// WithTeam says who is in the team now. Handing a bot over needs it.
func (s *Service) WithTeam(t team.Queries) *Service { s.team = t; return s }

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

// Create validates, checks the plan quota and persists a new workspace.
func (s *Service) Create(ctx context.Context, tenant identity.TenantID, owner identity.UserID, input workspace.Create) (workspace.Workspace, error) {
	if err := input.Validate(); err != nil {
		return workspace.Workspace{}, err
	}
	if err := s.plans.Allow(ctx, tenant, platform.ResourceWorkspace, 1); err != nil {
		return workspace.Workspace{}, err
	}
	now := s.now()
	w := workspace.Workspace{
		ID:          identity.NewWorkspaceID(),
		Tenant:      tenant,
		Owner:       owner,
		Handle:      input.Handle,
		Name:        strings.TrimSpace(input.Name),
		Description: strings.TrimSpace(input.Description),
		Bot:         input.Bot,
		Visibility:  input.Visibility.OrDefault(),
		WakePolicy:  workspace.WakeAnyone,
		ShowSession: true,
		Files:       file.AgentsFree,
		Reads:       workspace.ReachHere,
		Writes:      workspace.ReachHere,
		Outside:     workspace.OutsideThread,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Create(ctx, w); err != nil {
			return err
		}
		return s.events.Publish(ctx, workspace.NewCreated(w))
	})
	if err != nil {
		return workspace.Workspace{}, err
	}
	return w, nil
}

// Update changes one of the owner's workspaces.
func (s *Service) Update(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID, input workspace.Update) (workspace.Workspace, error) {
	if err := input.Validate(); err != nil {
		return workspace.Workspace{}, err
	}
	var w workspace.Workspace
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		current, err := s.repo.Lock(ctx, tenant, owner, id)
		if err != nil {
			return err
		}
		if input.OfBot() && !current.Bot {
			return errx.Validation("only a bot has limits on where it reads and writes")
		}
		merged, changed := input.Apply(current)
		w = merged
		if len(changed) == 0 {
			return nil
		}
		w.UpdatedAt = s.after(current)
		if err := s.repo.Update(ctx, w); err != nil {
			return err
		}
		return s.events.Publish(ctx, workspace.NewUpdated(w, changed))
	})
	if err != nil {
		return workspace.Workspace{}, err
	}
	return w, nil
}

// after is now, and always later than the last change of the locked workspace w:
// the clocks of two replicas may differ, and handovers are told apart by time.
func (s *Service) after(w workspace.Workspace) time.Time {
	at := s.now()
	if !at.After(w.UpdatedAt) {
		at = w.UpdatedAt.Add(time.Microsecond)
	}
	return at
}

// Delete takes one of the owner's workspaces away.
func (s *Service) Delete(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		w, err := s.repo.Lock(ctx, tenant, owner, id)
		if err != nil {
			return err
		}
		return s.erase(ctx, w, owner)
	})
}

// erase deletes the locked workspace w, as by.
func (s *Service) erase(ctx context.Context, w workspace.Workspace, by identity.UserID) error {
	at := s.now()
	w.DeletedAt, w.UpdatedAt = &at, at
	if err := s.repo.Delete(ctx, w); err != nil {
		return err
	}
	return s.events.Publish(ctx, workspace.NewDeleted(w, by))
}

// GetMany returns the known ones among ids, whoever owns them.
func (s *Service) GetMany(ctx context.Context, tenant identity.TenantID, ids []identity.WorkspaceID) ([]workspace.Workspace, error) {
	return s.repo.FindMany(ctx, tenant, ids)
}

// Get returns one of the owner's workspaces.
func (s *Service) Get(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID) (workspace.Workspace, error) {
	return s.repo.Find(ctx, tenant, owner, id)
}

// GetByHandle returns the workspace owner calls handle.
func (s *Service) GetByHandle(ctx context.Context, tenant identity.TenantID, owner identity.UserID, handle string) (workspace.Workspace, error) {
	return s.repo.FindByHandle(ctx, tenant, owner, handle)
}

// List returns the owner's workspaces, newest first.
func (s *Service) List(ctx context.Context, tenant identity.TenantID, owner identity.UserID, page query.Pagination) (query.Paginated[workspace.Workspace], error) {
	return s.repo.List(ctx, tenant, workspace.Filter{Owner: &owner}, page.Normalize())
}

// Directory returns the viewer's own workspaces and the ones of the tenant that
// the team may see, by owner and handle.
func (s *Service) Directory(ctx context.Context, tenant identity.TenantID, viewer identity.UserID, circle identity.Circle, page query.Pagination) (query.Paginated[workspace.Workspace], error) {
	return s.repo.ListVisible(ctx, tenant, viewer, circle, page.Normalize())
}

// GetVisible returns a workspace of any owner that the team may see.
func (s *Service) GetVisible(ctx context.Context, tenant identity.TenantID, id identity.WorkspaceID) (workspace.Workspace, error) {
	return s.repo.FindVisible(ctx, tenant, id)
}

// SetOwnerAway hides the workspaces of someone who left the team, or shows them
// again.
func (s *Service) SetOwnerAway(ctx context.Context, tenant identity.TenantID, owner identity.UserID, away bool) error {
	return s.repo.SetOwnerAway(ctx, tenant, owner, away)
}
