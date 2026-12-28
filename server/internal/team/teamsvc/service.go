// Package teamsvc implements team.Commands, team.Queries and team.Places, and
// resolves the tenant of a sign-in.
package teamsvc

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/platform"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/txn"
)

const (
	// standingFor is how long an answer of the identity provider is used again.
	standingFor = time.Minute
	// maxStandings bounds the memory of those answers.
	maxStandings = 10_000
	// addresses is how many are tried for a name.
	addresses = 50
)

type seat struct {
	tenant identity.TenantID
	user   identity.UserID
}

type remembered struct {
	standing team.Standing
	until    time.Time
}

// Service keeps the registry of teams.
type Service struct {
	repo      team.Store
	directory team.Queries
	tx        txn.Runner
	events    event.Publisher
	now       func() time.Time

	mu        sync.Mutex
	standings map[seat]remembered
}

var (
	_ team.Commands           = (*Service)(nil)
	_ team.Queries            = (*Service)(nil)
	_ team.Places             = (*Service)(nil)
	_ platform.TenantResolver = (*Service)(nil)
)

// New builds the service.
func New(repo team.Store, directory team.Queries, tx txn.Runner, events event.Publisher) *Service {
	return &Service{repo: repo, directory: directory, tx: tx, events: events, now: time.Now, standings: map[seat]remembered{}}
}

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

func isNotFound(err error) bool {
	var ex *errx.Error
	return errors.As(err, &ex) && ex.Type == errx.TypeNotFound
}

// address is the one to try at each attempt: acme, acme-2, acme-3…
func address(base string, attempt int) string {
	if attempt == 1 {
		return base
	}
	suffix := "-" + strconv.Itoa(attempt)
	if len(base)+len(suffix) > team.MaxSlugLen {
		base = strings.TrimRight(base[:team.MaxSlugLen-len(suffix)], "-")
	}
	return base + suffix
}

// Ensure implements team.Commands.
func (s *Service) Ensure(ctx context.Context, input team.Team) (team.Team, error) {
	input.Name = strings.TrimSpace(input.Name)
	base := team.SlugOf(input.Name)
	input.Slug = base
	if err := input.Validate(); err != nil {
		return team.Team{}, err
	}
	for attempt := 1; attempt <= addresses; attempt++ {
		// Look again after each collision: another replica may have added it.
		known, err := s.repo.Get(ctx, input.Tenant)
		if err == nil {
			if known.Organization == input.Organization && known.Name == input.Name {
				return known, nil
			}
			known.Organization, known.Name = input.Organization, input.Name
			return known, s.repo.Update(ctx, known)
		}
		if !isNotFound(err) {
			return team.Team{}, err
		}
		input.Slug = address(base, attempt)
		created, err := s.repo.Create(ctx, input)
		if err != nil {
			return team.Team{}, err
		}
		if created {
			return input, nil
		}
	}
	return team.Team{}, errx.Conflict("no free address for this server, or its organization belongs to another one")
}

// Join implements team.Commands.
func (s *Service) Join(ctx context.Context, tenant identity.TenantID, user identity.UserID, at time.Time) error {
	s.forget(tenant, user)
	_, err := s.repo.Join(ctx, tenant, user, at)
	return err
}

// Leave implements team.Commands.
func (s *Service) Leave(ctx context.Context, tenant identity.TenantID, user identity.UserID, at time.Time) error {
	s.forget(tenant, user)
	return s.repo.Leave(ctx, tenant, user, at)
}

// Resolve implements platform.TenantResolver.
func (s *Service) Resolve(ctx context.Context, organization identity.OrganizationID) (platform.Tenant, error) {
	t, err := s.repo.FindByOrganization(ctx, organization)
	return platform.Tenant{ID: t.Tenant, Name: t.Name}, err
}

// Standing implements team.Queries: what the identity provider says now, except
// that whoever left is out.
func (s *Service) Standing(ctx context.Context, tenant identity.TenantID, user identity.UserID) (team.Standing, error) {
	m, err := s.member(ctx, tenant, user)
	if err != nil || m.Out() {
		return team.Standing{}, err
	}
	return s.directory.Standing(ctx, tenant, user)
}

// Active implements team.Queries.
func (s *Service) Active(ctx context.Context, tenant identity.TenantID) ([]identity.UserID, error) {
	return s.directory.Active(ctx, tenant)
}

// Enter implements team.Places.
func (s *Service) Enter(ctx context.Context, visitor team.Visitor, slug string) (team.Place, error) {
	if err := visitor.Validate(); err != nil {
		return team.Place{}, err
	}
	t, err := s.repo.FindBySlug(ctx, slug)
	if err != nil {
		return team.Place{}, err
	}
	m, err := s.member(ctx, t.Tenant, visitor.User)
	if err != nil {
		return team.Place{}, err
	}
	if m.Out() {
		return team.Place{}, team.ErrNoTeam()
	}
	standing, err := s.standing(ctx, t.Tenant, visitor.User)
	if err != nil {
		return team.Place{}, err
	}
	if !standing.Active {
		return team.Place{}, team.ErrNoTeam()
	}
	if m.JoinedAt.IsZero() {
		if err := s.arrive(ctx, t, visitor); err != nil {
			return team.Place{}, err
		}
	}
	return team.Place{Team: t, Standing: standing}, nil
}

// Admit implements team.Places.
func (s *Service) Admit(ctx context.Context, tenant identity.TenantID, user identity.UserID) (team.Team, error) {
	m, err := s.member(ctx, tenant, user)
	if err != nil {
		return team.Team{}, err
	}
	if m.Out() {
		return team.Team{}, team.ErrNoTeam()
	}
	return s.repo.Get(ctx, tenant)
}

// Mine implements team.Places.
func (s *Service) Mine(ctx context.Context, user identity.UserID) ([]team.Team, error) {
	return s.repo.ListByUser(ctx, user)
}

// arrive records someone who enters a team for the first time.
func (s *Service) arrive(ctx context.Context, t team.Team, visitor team.Visitor) error {
	now := s.now().UTC()
	return s.tx.Do(ctx, func(ctx context.Context) error {
		joined, err := s.repo.Join(ctx, t.Tenant, visitor.User, now)
		if err != nil || !joined {
			return err
		}
		return s.events.Publish(ctx, team.NewEntered(t, visitor, now))
	})
}

// member returns the zero Member for someone never seen in the team: the
// identity provider decides about them.
func (s *Service) member(ctx context.Context, tenant identity.TenantID, user identity.UserID) (team.Member, error) {
	m, err := s.repo.Member(ctx, tenant, user)
	if isNotFound(err) {
		return team.Member{}, nil
	}
	return m, err
}

func (s *Service) standing(ctx context.Context, tenant identity.TenantID, user identity.UserID) (team.Standing, error) {
	key := seat{tenant, user}
	s.mu.Lock()
	known, ok := s.standings[key]
	s.mu.Unlock()
	if ok && s.now().Before(known.until) {
		return known.standing, nil
	}
	standing, err := s.directory.Standing(ctx, tenant, user)
	if err != nil || !standing.Active {
		return standing, err // someone who has just been let in enters at once
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.standings) >= maxStandings {
		clear(s.standings)
	}
	s.standings[key] = remembered{standing: standing, until: s.now().Add(standingFor)}
	return standing, nil
}

func (s *Service) forget(tenant identity.TenantID, user identity.UserID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.standings, seat{tenant, user})
}
