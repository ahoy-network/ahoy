// Package appearancesvc has the use cases of the appearance domain.
package appearancesvc

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/appearance"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Service implements appearance.Commands and appearance.Queries.
type Service struct {
	repo   appearance.Repository
	finder appearance.Finder
}

var (
	_ appearance.Commands = (*Service)(nil)
	_ appearance.Queries  = (*Service)(nil)
)

// New returns a Service.
func New(repo appearance.Repository, finder appearance.Finder) *Service {
	return &Service{repo: repo, finder: finder}
}

// Choose implements appearance.Commands.
func (s *Service) Choose(ctx context.Context, tenant identity.TenantID, user identity.UserID, a appearance.Appearance) error {
	if err := a.Validate(); err != nil {
		return err
	}
	return s.repo.Save(ctx, tenant, user, a)
}

// Of implements appearance.Queries.
func (s *Service) Of(ctx context.Context, user identity.UserID) (appearance.Appearance, error) {
	return s.finder.Find(ctx, user)
}
