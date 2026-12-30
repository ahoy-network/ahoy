// Package machinesvc implements machine.Commands and machine.Queries.
package machinesvc

import (
	"context"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/machine"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/txn"
)

// usedEvery is how often the use of a machine is written down at most.
const usedEvery = time.Minute

// Deps are what the service needs.
type Deps struct {
	Repository machine.Store
	Tx         txn.Runner
	Events     event.Publisher
}

// Service orchestrates the use cases of machines.
type Service struct {
	repo   machine.Store
	tx     txn.Runner
	events event.Publisher
	now    func() time.Time
}

var (
	_ machine.Commands = (*Service)(nil)
	_ machine.Queries  = (*Service)(nil)
)

// New builds the service.
func New(d Deps) *Service {
	return &Service{
		repo: d.Repository, tx: d.Tx, events: d.Events,
		now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
	}
}

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

// SignIn issues the credential of a machine to the person.
func (s *Service) SignIn(ctx context.Context, tenant identity.TenantID, user identity.UserID, input machine.SignIn) (machine.Issued, error) {
	if err := input.Validate(); err != nil {
		return machine.Issued{}, err
	}
	secret, err := machine.NewSecret(tenant)
	if err != nil {
		return machine.Issued{}, err
	}
	m := machine.Machine{
		ID: identity.NewMachineID(), Tenant: tenant, User: user, Name: strings.TrimSpace(input.Name),
		Hint: machine.HintOf(secret), Hash: machine.HashOf(secret), CreatedAt: s.now(),
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Create(ctx, m); err != nil {
			return err
		}
		return s.events.Publish(ctx, machine.NewSignedIn(m))
	})
	if err != nil {
		return machine.Issued{}, err
	}
	return machine.Issued{Machine: m, Secret: secret}, nil
}

// Revoke signs the person out of one of their machines.
func (s *Service) Revoke(ctx context.Context, user identity.UserID, id identity.MachineID) (machine.Machine, error) {
	m, err := s.repo.FindByUser(ctx, user, id)
	if err != nil {
		return machine.Machine{}, err
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		var err error
		if m, err = s.repo.Lock(ctx, m.Tenant, user, id); err != nil {
			return err
		}
		if m.Revoked() {
			return nil
		}
		at := s.now()
		m.RevokedAt = &at
		if err := s.repo.Update(ctx, m); err != nil {
			return err
		}
		return s.events.Publish(ctx, machine.NewRevoked(m, at))
	})
	if err != nil {
		return machine.Machine{}, err
	}
	return m, nil
}

// Limit makes one of the person's machines serve one team, or every one.
func (s *Service) Limit(ctx context.Context, user identity.UserID, id identity.MachineID, only identity.TenantID) (machine.Machine, error) {
	m, err := s.repo.FindByUser(ctx, user, id)
	if err != nil {
		return machine.Machine{}, err
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		var err error
		if m, err = s.repo.Lock(ctx, m.Tenant, user, id); err != nil {
			return err
		}
		if m.Revoked() {
			return errx.Conflict("this machine is signed out")
		}
		if m.Only == only {
			return nil
		}
		m.Only = only
		if err := s.repo.Update(ctx, m); err != nil {
			return err
		}
		return s.events.Publish(ctx, machine.NewLimitChanged(m, s.now()))
	})
	if err != nil {
		return machine.Machine{}, err
	}
	return m, nil
}

// Authenticate returns who a secret speaks for.
func (s *Service) Authenticate(ctx context.Context, secret string) (machine.Access, error) {
	tenant, hash, err := machine.ParseSecret(secret)
	if err != nil {
		return machine.Access{}, err
	}
	m, err := s.repo.FindByHash(ctx, tenant, hash)
	if err != nil {
		var e *errx.Error
		if errx.As(err, &e) && e.Type == errx.TypeNotFound {
			return machine.Access{}, machine.ErrInvalidSecret()
		}
		return machine.Access{}, err
	}
	if m.Revoked() {
		return machine.Access{}, machine.ErrInvalidSecret()
	}
	if now := s.now(); m.LastUsedAt == nil || now.Sub(*m.LastUsedAt) >= usedEvery {
		if err := s.repo.MarkUsed(ctx, tenant, m.ID, now); err != nil {
			return machine.Access{}, err
		}
	}
	return machine.Access{Machine: m.ID, Name: m.Name, User: m.User, Only: m.Only}, nil
}

// List returns the person's machines.
func (s *Service) List(ctx context.Context, user identity.UserID, former bool, page query.Pagination) (query.Paginated[machine.Machine], error) {
	return s.repo.ListByUser(ctx, user, former, page)
}

// Get returns one of the person's machines.
func (s *Service) Get(ctx context.Context, user identity.UserID, id identity.MachineID) (machine.Machine, error) {
	return s.repo.FindByUser(ctx, user, id)
}
