// Package connectedappsvc implements connectedapp.Commands and
// connectedapp.Queries.
package connectedappsvc

import (
	"context"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/connectedapp"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/platform"
	"github.com/ahoy-network/ahoy/server/internal/txn"
)

// usedEvery is how often the use of an app is written down at most.
const usedEvery = time.Minute

// Deps are what the service needs.
type Deps struct {
	Repository connectedapp.Repository
	Verifier   connectedapp.Verifier // nil lets no app in
	Tenants    platform.TenantResolver
	Members    connectedapp.Members
	Enrollment connectedapp.Enrollment
	Tx         txn.Runner
	Events     event.Publisher
}

// Service orchestrates the use cases of connected apps.
type Service struct {
	repo       connectedapp.Repository
	verifier   connectedapp.Verifier
	tenants    platform.TenantResolver
	members    connectedapp.Members
	enrollment connectedapp.Enrollment
	tx         txn.Runner
	events     event.Publisher
	now        func() time.Time
}

var (
	_ connectedapp.Commands = (*Service)(nil)
	_ connectedapp.Queries  = (*Service)(nil)
)

// New builds the service.
func New(d Deps) *Service {
	return &Service{
		repo: d.Repository, verifier: d.Verifier, tenants: d.Tenants, members: d.Members, enrollment: d.Enrollment, tx: d.Tx, events: d.Events,
		now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
	}
}

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

func isNotFound(err error) bool {
	var e *errx.Error
	return errx.As(err, &e) && e.Type == errx.TypeNotFound
}

// Authenticate returns who a token speaks for.
func (s *Service) Authenticate(ctx context.Context, token string) (connectedapp.Access, error) {
	if s.verifier == nil {
		return connectedapp.Access{}, connectedapp.ErrNotConnected()
	}
	grant, err := s.verifier.Verify(ctx, token)
	if err != nil {
		return connectedapp.Access{}, err
	}
	if err := grant.Validate(); err != nil {
		return connectedapp.Access{}, connectedapp.ErrNotConnected()
	}
	tenant, err := s.tenants.Resolve(ctx, grant.Organization)
	if isNotFound(err) {
		return connectedapp.Access{}, connectedapp.ErrNotConnected()
	}
	if err != nil {
		return connectedapp.Access{}, err
	}
	a, err := s.repo.Find(ctx, tenant.ID, grant.User, grant.Client)
	if isNotFound(err) || err == nil && !a.Connected() && a.Allows(grant.SignedInAt) {
		a, err = s.connect(ctx, tenant.ID, grant)
	}
	if err != nil {
		return connectedapp.Access{}, err
	}
	if !a.Allows(grant.SignedInAt) {
		return connectedapp.Access{}, connectedapp.ErrNotConnected()
	}
	if now := s.now(); now.Sub(a.LastUsedAt) >= usedEvery {
		if err := s.repo.MarkUsed(ctx, a.Tenant, a.ID, now); err != nil {
			return connectedapp.Access{}, err
		}
	}
	return connectedapp.Access{App: a.ID, Name: a.Name, Tenant: a.Tenant, User: a.User}, nil
}

// connect adds the app, or brings back one that was disconnected before this
// sign-in. Two requests of the app may arrive together. A token outlives by some
// minutes the place in the team of whoever left it.
func (s *Service) connect(ctx context.Context, tenant identity.TenantID, grant connectedapp.Grant) (connectedapp.App, error) {
	if left, err := s.members.HasLeft(ctx, tenant, grant.User); err != nil {
		return connectedapp.App{}, err
	} else if left {
		return connectedapp.App{}, connectedapp.ErrNotConnected()
	}
	now := s.now()
	a := connectedapp.App{
		ID: identity.NewConnectedAppID(), Tenant: tenant, User: grant.User, Client: grant.Client, Name: connectedapp.NameOf(grant.Client),
		ConnectedAt: now, LastUsedAt: now,
	}
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		created, err := s.repo.Create(ctx, a)
		if err != nil {
			return err
		}
		if created {
			return s.events.Publish(ctx, connectedapp.NewConnected(a))
		}
		there, err := s.repo.Find(ctx, tenant, grant.User, grant.Client)
		if err != nil {
			return err
		}
		if there, err = s.repo.Lock(ctx, tenant, grant.User, there.ID); err != nil {
			return err
		}
		a = there
		if a.Connected() || !a.Allows(grant.SignedInAt) {
			return nil
		}
		a.ConnectedAt, a.LastUsedAt, a.DisconnectedAt = now, now, nil
		if err := s.repo.Update(ctx, a); err != nil {
			return err
		}
		return s.events.Publish(ctx, connectedapp.NewConnected(a))
	})
	return a, err
}

// Held checks that an app has been connected since a moment.
func (s *Service) Held(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.ConnectedAppID, since time.Time) error {
	there, err := s.repo.List(ctx, tenant, user)
	if err != nil {
		return err
	}
	for _, a := range there {
		if a.ID == id && !a.ConnectedAt.After(since) {
			return nil
		}
	}
	return connectedapp.ErrNotConnected()
}

// Disconnect stops an app of the person.
func (s *Service) Disconnect(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.ConnectedAppID) (connectedapp.App, error) {
	var a connectedapp.App
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		var err error
		a, err = s.disconnect(ctx, tenant, user, id)
		return err
	})
	if err != nil {
		return connectedapp.App{}, err
	}
	return a, nil
}

func (s *Service) disconnect(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.ConnectedAppID) (connectedapp.App, error) {
	a, err := s.repo.Lock(ctx, tenant, user, id)
	if err != nil || !a.Connected() {
		return a, err
	}
	at := s.now()
	a = a.Disconnect(at)
	if err := s.repo.Update(ctx, a); err != nil {
		return a, err
	}
	return a, s.events.Publish(ctx, connectedapp.NewDisconnected(a, at))
}

// Enroll lets someone sign in from apps.
func (s *Service) Enroll(ctx context.Context, tenant identity.TenantID, user identity.UserID) error {
	return s.enrollment.AllowApps(ctx, tenant, user)
}

// DisconnectAll stops the apps of someone who left the team.
func (s *Service) DisconnectAll(ctx context.Context, tenant identity.TenantID, user identity.UserID) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		there, err := s.repo.List(ctx, tenant, user)
		if err != nil {
			return err
		}
		for _, a := range there {
			if _, err := s.disconnect(ctx, tenant, user, a.ID); err != nil {
				return err
			}
		}
		return nil
	})
}

// List returns the connected apps of the person.
func (s *Service) List(ctx context.Context, tenant identity.TenantID, user identity.UserID) ([]connectedapp.App, error) {
	return s.repo.List(ctx, tenant, user)
}
