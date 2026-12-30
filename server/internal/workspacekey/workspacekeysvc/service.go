// Package workspacekeysvc implements workspacekey.Commands and workspacekey.Queries.
package workspacekeysvc

import (
	"context"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey"
)

// usedEvery is how often the use of a key is written down at most.
const usedEvery = time.Minute

// Deps are what the service needs.
type Deps struct {
	Repository workspacekey.Repository
	Workspaces workspace.Queries
	Tx         txn.Runner
	Events     event.Publisher
}

// Service orchestrates the use cases of keys.
type Service struct {
	repo       workspacekey.Repository
	workspaces workspace.Queries
	tx         txn.Runner
	events     event.Publisher
	now        func() time.Time
}

var (
	_ workspacekey.Commands = (*Service)(nil)
	_ workspacekey.Queries  = (*Service)(nil)
)

// New builds the service.
func New(d Deps) *Service {
	return &Service{
		repo: d.Repository, workspaces: d.Workspaces, tx: d.Tx, events: d.Events,
		now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
	}
}

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

// own returns the workspace when it is the owner's.
func (s *Service) own(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID) (workspace.Workspace, error) {
	return s.workspaces.Get(ctx, tenant, owner, id)
}

// Create makes a key for one of the owner's workspaces.
func (s *Service) Create(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID, input workspacekey.Create) (workspacekey.Issued, error) {
	if err := input.Validate(); err != nil {
		return workspacekey.Issued{}, err
	}
	if _, err := s.own(ctx, tenant, owner, id); err != nil {
		return workspacekey.Issued{}, err
	}
	secret, err := workspacekey.NewSecret(tenant)
	if err != nil {
		return workspacekey.Issued{}, err
	}
	key := workspacekey.Key{
		ID: identity.NewWorkspaceKeyID(), Tenant: tenant, Workspace: id, Owner: owner,
		Name: strings.TrimSpace(input.Name), Hint: workspacekey.HintOf(secret), Hash: workspacekey.HashOf(secret), Share: input.Share, CreatedAt: s.now(),
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Create(ctx, key); err != nil {
			return err
		}
		return s.events.Publish(ctx, workspacekey.NewCreated(key))
	})
	if err != nil {
		return workspacekey.Issued{}, err
	}
	return workspacekey.Issued{Key: key, Secret: secret}, nil
}

// Revoke stops a key of one of the owner's workspaces.
func (s *Service) Revoke(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID, key identity.WorkspaceKeyID) (workspacekey.Key, error) {
	if _, err := s.own(ctx, tenant, owner, id); err != nil {
		return workspacekey.Key{}, err
	}
	return s.revoke(ctx, tenant, id, key)
}

// RevokeWorkspace stops the keys of a deleted workspace. It does not ask for
// the workspace, which is gone.
func (s *Service) RevokeWorkspace(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID) error {
	// All are read before any is revoked: a revoked one leaves the list, and the
	// next page would skip as many.
	var all []workspacekey.Key
	for {
		found, err := s.repo.List(ctx, tenant, id, query.Pagination{Limit: query.MaxLimit, Offset: len(all)})
		if err != nil {
			return err
		}
		all = append(all, found.Items...)
		if len(found.Items) == 0 || len(all) >= found.Page.Total {
			break
		}
	}
	for _, k := range all {
		if k.Owner != owner {
			continue
		}
		if _, err := s.revoke(ctx, tenant, id, k.ID); err != nil {
			return err
		}
	}
	return nil
}

// revoke stops one key, unless it was already stopped.
func (s *Service) revoke(ctx context.Context, tenant identity.TenantID, id identity.WorkspaceID, key identity.WorkspaceKeyID) (workspacekey.Key, error) {
	var k workspacekey.Key
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		var err error
		if k, err = s.repo.Lock(ctx, tenant, id, key); err != nil || k.Revoked() {
			return err
		}
		at := s.now()
		k.RevokedAt = &at
		if err := s.repo.Update(ctx, k); err != nil {
			return err
		}
		return s.events.Publish(ctx, workspacekey.NewRevoked(k, at))
	})
	return k, err
}

// Authenticate returns who a secret speaks for.
func (s *Service) Authenticate(ctx context.Context, secret string) (workspacekey.Access, error) {
	tenant, hash, err := workspacekey.ParseSecret(secret)
	if err != nil {
		return workspacekey.Access{}, err
	}
	k, err := s.repo.FindByHash(ctx, tenant, hash)
	if err != nil {
		var e *errx.Error
		if errx.As(err, &e) && e.Type == errx.TypeNotFound {
			return workspacekey.Access{}, errx.Unauthorized("invalid workspace key")
		}
		return workspacekey.Access{}, err
	}
	if k.Revoked() {
		return workspacekey.Access{}, errx.Unauthorized("invalid workspace key")
	}
	if now := s.now(); k.LastUsedAt == nil || now.Sub(*k.LastUsedAt) >= usedEvery {
		if err := s.repo.MarkUsed(ctx, tenant, k.ID, now); err != nil {
			return workspacekey.Access{}, err
		}
	}
	return workspacekey.Access{Key: k.ID, Name: k.Name, Tenant: k.Tenant, Workspace: k.Workspace, Owner: k.Owner, Share: k.Share}, nil
}

// List returns the keys of one of the owner's workspaces.
func (s *Service) List(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID, page query.Pagination) (query.Paginated[workspacekey.Key], error) {
	if _, err := s.own(ctx, tenant, owner, id); err != nil {
		return query.Paginated[workspacekey.Key]{}, err
	}
	return s.repo.List(ctx, tenant, id, page)
}
