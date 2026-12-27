// Package auditsvc implements audit.Commands and audit.Queries.
package auditsvc

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/audit"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
)

// Service appends to and reads the log.
type Service struct{ repo audit.Repository }

var (
	_ audit.Commands = (*Service)(nil)
	_ audit.Queries  = (*Service)(nil)
)

// New builds the service.
func New(repo audit.Repository) *Service { return &Service{repo: repo} }

// Record appends an entry.
func (s *Service) Record(ctx context.Context, entry audit.Entry) error {
	if err := entry.Validate(); err != nil {
		return err
	}
	return s.repo.Append(ctx, entry)
}

// List returns entries, newest first.
func (s *Service) List(ctx context.Context, tenant identity.TenantID, filter audit.Filter, page query.Pagination) (query.Paginated[audit.Entry], error) {
	return s.repo.List(ctx, tenant, filter, page.Normalize())
}
