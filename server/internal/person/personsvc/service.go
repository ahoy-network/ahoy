// Package personsvc implements person.Commands and person.Queries.
package personsvc

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/txn"
)

// numberedHandles is how many of ann, ann-2, ann-3... are tried before using
// part of the user id.
const numberedHandles = 20

// Service orchestrates the directory use cases.
type Service struct {
	repo   person.Repository
	tx     txn.Runner
	events event.Publisher
	now    func() time.Time
}

var (
	_ person.Commands = (*Service)(nil)
	_ person.Queries  = (*Service)(nil)
)

// New builds the service.
func New(repo person.Repository, tx txn.Runner, events event.Publisher) *Service {
	return &Service{repo: repo, tx: tx, events: events, now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }}
}

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

func isType(err error, t errx.Type) bool {
	var ex *errx.Error
	return errors.As(err, &ex) && ex.Type == t
}

// RecordSignIn adds or refreshes the person.
func (s *Service) RecordSignIn(ctx context.Context, input person.SignIn) error {
	if err := input.Validate(); err != nil {
		return err
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		for attempt := 1; attempt <= numberedHandles+1; attempt++ {
			// Look again after each collision: it may have been this same
			// person, added meanwhile by another sign-in.
			known, err := s.repo.Lock(ctx, input.Tenant, input.User)
			if err == nil {
				return s.refresh(ctx, known, input)
			}
			if !isType(err, errx.TypeNotFound) {
				return err
			}
			p := person.Person{
				Tenant: input.Tenant, User: input.User, Organization: input.Organization, Handle: handle(input, attempt),
				Profile: person.Profile{Name: strings.TrimSpace(input.Name)}, Email: strings.TrimSpace(input.Email), CreatedAt: input.At, LastSeenAt: input.At,
			}
			created, err := s.repo.Create(ctx, p)
			if err != nil {
				return err
			}
			if created {
				return s.events.Publish(ctx, person.NewJoined(p))
			}
		}
		return errx.Conflict("no free handle for " + input.User.String())
	})
}

func (s *Service) refresh(ctx context.Context, p person.Person, input person.SignIn) error {
	p.Organization, p.LastSeenAt = input.Organization, input.At
	if name := strings.TrimSpace(input.Name); name != "" {
		p.Name = name
	}
	if email := strings.TrimSpace(input.Email); email != "" {
		p.Email = email
	}
	return s.repo.Refresh(ctx, p)
}

// handle is the candidate for an attempt: ann, ann-2, ..., ann-1f0c9a2b.
func handle(input person.SignIn, attempt int) string {
	base := input.BaseHandle()
	suffix := ""
	switch {
	case attempt > numberedHandles:
		suffix = "-" + input.User.String()[:8]
	case attempt > 1:
		suffix = "-" + strconv.Itoa(attempt)
	}
	if room := person.MaxHandleLen - len(suffix); len(base) > room {
		base = strings.TrimRight(base[:room], "-")
	}
	return base + suffix
}

// ChangeHandle renames the caller.
func (s *Service) ChangeHandle(ctx context.Context, tenant identity.TenantID, user identity.UserID, input person.ChangeHandle) (person.Person, error) {
	if err := input.Validate(); err != nil {
		return person.Person{}, err
	}
	var p person.Person
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		var err error
		if p, err = s.repo.Lock(ctx, tenant, user); err != nil {
			return err
		}
		if p.Handle == input.Handle {
			return nil
		}
		if err := s.repo.UpdateHandle(ctx, tenant, user, input.Handle); err != nil {
			return err
		}
		from := p.Handle
		p.Handle = input.Handle
		return s.events.Publish(ctx, person.NewHandleChanged(p, from, s.now()))
	})
	if err != nil {
		return person.Person{}, err
	}
	return p, nil
}

// ChangeProfile replaces the caller's profile.
func (s *Service) ChangeProfile(ctx context.Context, tenant identity.TenantID, user identity.UserID, input person.Profile) (person.Person, error) {
	if err := input.Validate(); err != nil {
		return person.Person{}, err
	}
	var p person.Person
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		current, err := s.repo.Lock(ctx, tenant, user)
		if err != nil {
			return err
		}
		merged, changed := current.With(input)
		p = merged
		if len(changed) == 0 {
			return nil
		}
		if err := s.repo.UpdateProfile(ctx, p); err != nil {
			return err
		}
		return s.events.Publish(ctx, person.NewProfileChanged(p, changed, s.now()))
	})
	if err != nil {
		return person.Person{}, err
	}
	return p, nil
}

// Get returns one person of the team.
func (s *Service) Get(ctx context.Context, tenant identity.TenantID, user identity.UserID) (person.Person, error) {
	return s.repo.Find(ctx, tenant, user)
}

// GetByHandle returns the person of the team with that handle.
func (s *Service) GetByHandle(ctx context.Context, tenant identity.TenantID, handle string) (person.Person, error) {
	return s.repo.FindByHandle(ctx, tenant, handle)
}

// GetMany returns the known ones among users.
func (s *Service) GetMany(ctx context.Context, tenant identity.TenantID, users []identity.UserID) ([]person.Person, error) {
	return s.repo.FindMany(ctx, tenant, users)
}

// List returns who is in circle, by handle.
func (s *Service) List(ctx context.Context, tenant identity.TenantID, circle identity.Circle, page query.Pagination) (query.Paginated[person.Person], error) {
	return s.repo.List(ctx, tenant, circle, page.Normalize())
}

// Here records that someone has Ahoy in front of them.
func (s *Service) Here(ctx context.Context, tenant identity.TenantID, user identity.UserID) (bool, error) {
	arrived := false
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		p, err := s.repo.Lock(ctx, tenant, user)
		if isType(err, errx.TypeNotFound) {
			return nil // it is made moments after their first sign-in
		}
		if err != nil || p.HidesPresence {
			return err
		}
		now := s.now()
		arrived = !p.Online(now)
		p.HereAt = now
		return s.repo.UpdatePresence(ctx, p)
	})
	return arrived && err == nil, err
}

// HidePresence hides when the caller is here, or shows it again.
func (s *Service) HidePresence(ctx context.Context, tenant identity.TenantID, user identity.UserID, hide bool) (person.Person, error) {
	var p person.Person
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		var err error
		if p, err = s.repo.Lock(ctx, tenant, user); err != nil || p.HidesPresence == hide {
			return err
		}
		p.HidesPresence, p.HereAt = hide, time.Time{}
		if !hide {
			p.HereAt = s.now() // they are here to ask for it
		}
		if err := s.repo.UpdatePresence(ctx, p); err != nil {
			return err
		}
		return s.events.Publish(ctx, person.NewProfileChanged(p, []string{"presence"}, s.now()))
	})
	if err != nil {
		return person.Person{}, err
	}
	return p, nil
}

// SetAway records whether someone left the team.
func (s *Service) SetAway(ctx context.Context, tenant identity.TenantID, user identity.UserID, away bool) error {
	return s.repo.SetAway(ctx, tenant, user, away)
}
