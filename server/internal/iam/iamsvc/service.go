// Package iamsvc implements iam.Commands and iam.Queries.
package iamsvc

import (
	"context"
	"log/slog"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/iam"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Service provisions the identity provider and remembers the outcome.
type Service struct {
	provisioner iam.Provisioner
	repo        iam.Repository
	log         *slog.Logger
}

var (
	_ iam.Commands = (*Service)(nil)
	_ iam.Queries  = (*Service)(nil)
)

// New builds the service.
func New(p iam.Provisioner, repo iam.Repository, log *slog.Logger) *Service {
	return &Service{provisioner: p, repo: repo, log: log}
}

// Provision runs the provisioner and stores its result.
func (s *Service) Provision(ctx context.Context, tenant identity.TenantID, spec iam.Spec) (iam.Result, error) {
	if len(spec.RedirectURIs) == 0 {
		return iam.Result{}, errx.Validation("at least one redirect URI is required")
	}
	result, err := s.provisioner.Ensure(ctx, spec)
	if err != nil {
		return iam.Result{}, err
	}
	result.Grants = spec.Grants()
	if err := s.repo.Save(ctx, tenant, result); err != nil {
		return iam.Result{}, err
	}
	s.log.Info("identity provider provisioned", "environment", result.EnvironmentID,
		"application", result.ApplicationID, "resource", result.ResourceID)
	return result, nil
}

// Provisioned returns the stored result.
func (s *Service) Provisioned(ctx context.Context, tenant identity.TenantID) (iam.Result, error) {
	return s.repo.Find(ctx, tenant)
}
