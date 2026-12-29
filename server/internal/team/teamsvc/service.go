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
	// attempts is how many are tried for a name.
	attempts = 50
	// maxStaff is how many teams have who is in them remembered.
	maxStaff = 1_000
	// tokensLast is longer than any access token does.
	tokensLast = time.Hour
)

type seat struct {
	tenant identity.TenantID
	user   identity.UserID
}

type remembered struct {
	standing team.Standing
	asked    time.Time
}

// serves reports whether the answer is still good for m. One from around a
// change of their role may be older than the change, here or in another replica.
func (r remembered) serves(m team.Member, now time.Time) bool {
	return now.Before(r.asked.Add(standingFor)) && (m.RoleChangedAt == nil || r.asked.After(m.RoleChangedAt.Add(standingFor)))
}

// creator is whether someone may create teams.
type creator struct {
	may   bool
	until time.Time
}

// staff is who is in a team.
type staff struct {
	everyone []team.Colleague
	until    time.Time
}

// address is the confirmed email of someone, empty without one.
type address struct {
	email string
	until time.Time
}

// mail is whether invitations are sent by email.
type mail struct {
	sends bool
	until time.Time
}

// Deps are what the service needs.
type Deps struct {
	Store       team.Store
	Directory   team.Directory
	Enrollment  team.Enrollment
	Recruitment team.Recruitment
	Founders    platform.Founders
	Tx          txn.Runner
	Events      event.Publisher
	// First is the team of the installation itself, which nobody deletes.
	First identity.TenantID
}

// Service keeps the registry of teams.
type Service struct {
	repo        team.Store
	directory   team.Directory
	enrollment  team.Enrollment
	recruitment team.Recruitment
	founders    platform.Founders
	tx          txn.Runner
	events      event.Publisher
	first       identity.TenantID
	now         func() time.Time

	mu        sync.Mutex
	standings map[seat]remembered
	creators  map[identity.UserID]creator
	staff     map[identity.TenantID]staff
	written   map[string]time.Time // when an address last got an email because of a link
	addresses map[identity.UserID]address
	mail      mail
}

var (
	_ team.Commands           = (*Service)(nil)
	_ team.Queries            = (*Service)(nil)
	_ team.Places             = (*Service)(nil)
	_ team.Guests             = (*Service)(nil)
	_ team.Onboarding         = (*Service)(nil)
	_ team.Inviting           = (*Service)(nil)
	_ team.Joining            = (*Service)(nil)
	_ team.Invitations        = (*Service)(nil)
	_ platform.TenantResolver = (*Service)(nil)
)

// New builds the service.
func New(d Deps) *Service {
	return &Service{
		repo: d.Store, directory: d.Directory, enrollment: d.Enrollment, recruitment: d.Recruitment, founders: d.Founders, tx: d.Tx, events: d.Events, first: d.First,
		now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }, standings: map[seat]remembered{}, creators: map[identity.UserID]creator{}, staff: map[identity.TenantID]staff{},
		written: map[string]time.Time{}, addresses: map[identity.UserID]address{},
	}
}

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

func isNotFound(err error) bool {
	var ex *errx.Error
	return errors.As(err, &ex) && ex.Type == errx.TypeNotFound
}

// slugAt is the address to try at each attempt: acme, acme-2, acme-3…
func slugAt(base string, attempt int) string {
	if attempt == 1 {
		return base
	}
	suffix := "-" + strconv.Itoa(attempt)
	if len(base)+len(suffix) > team.MaxSlugLen {
		base = strings.TrimRight(base[:team.MaxSlugLen-len(suffix)], "-")
	}
	return base + suffix
}

// Ensure implements team.Commands. The name is the one it started with: from
// then on its people give it.
func (s *Service) Ensure(ctx context.Context, input team.Team) (team.Team, error) {
	input.Name = strings.TrimSpace(input.Name)
	input.Slug = team.SlugOf(input.Name)
	if err := input.Validate(); err != nil {
		return team.Team{}, err
	}
	return s.register(ctx, input)
}

// register adds a team at the first free address, or brings the organization
// of a known one up to date.
func (s *Service) register(ctx context.Context, input team.Team) (team.Team, error) {
	base := input.Slug
	for attempt := 1; attempt <= attempts; attempt++ {
		// Look again after each collision: another replica may have added it.
		known, err := s.repo.Get(ctx, input.Tenant)
		if err == nil {
			if known.Organization == input.Organization {
				return known, nil
			}
			known.Organization = input.Organization
			return known, s.repo.Update(ctx, known)
		}
		if !isNotFound(err) {
			return team.Team{}, err
		}
		input.Slug = slugAt(base, attempt)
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
	err := s.alter(ctx, tenant, func(ctx context.Context, _ team.Team) error {
		before, err := s.member(ctx, tenant, user)
		if err != nil {
			return err
		}
		if !before.JoinedAt.IsZero() && !before.Out() {
			return s.refresh(ctx, before)
		}
		door, err := s.repo.Door(ctx, tenant)
		if err != nil || door.Paused {
			return err
		}
		// Whoever is no longer in the team counts as a guest until they return.
		standing, err := s.directory.Standing(ctx, tenant, user)
		if err != nil {
			return err
		}
		joined, err := s.repo.Join(ctx, tenant, user, at, standing.Guest())
		if err != nil || !joined {
			return err
		}
		arrived := team.NewArrived(tenant, user, at)
		if before.Out() {
			return s.events.Publish(ctx, team.NewReturned(tenant, user, at), arrived)
		}
		return s.events.Publish(ctx, arrived)
	})
	if isNotFound(err) { // deleted since
		return nil
	}
	return err
}

// refresh brings what Ahoy knows of someone in the team up to date with the
// identity provider, where their role may have been changed too.
func (s *Service) refresh(ctx context.Context, m team.Member) error {
	standing, err := s.directory.Standing(ctx, m.Tenant, m.User)
	if err != nil || !standing.Active || standing.Guest() == m.Guest {
		return err
	}
	return s.repo.MarkRole(ctx, m.Tenant, m.User, s.now(), standing.Guest())
}

// Resolve implements platform.TenantResolver.
func (s *Service) Resolve(ctx context.Context, organization identity.OrganizationID) (platform.Tenant, error) {
	t, err := s.repo.FindByOrganization(ctx, organization)
	return platform.Tenant{ID: t.Tenant, Name: t.Name}, err
}

// Standing implements team.Queries: what the identity provider says now, except
// that whoever left is out, and so is whoever has not arrived while the
// invitations are paused.
func (s *Service) Standing(ctx context.Context, tenant identity.TenantID, user identity.UserID) (team.Standing, error) {
	if _, in, err := s.inside(ctx, tenant, user); err != nil || !in {
		return team.Standing{}, err
	}
	return s.directory.Standing(ctx, tenant, user)
}

// Recent implements team.Places.
func (s *Service) Recent(ctx context.Context, tenant identity.TenantID, user identity.UserID) (team.Standing, error) {
	m, in, err := s.inside(ctx, tenant, user)
	if err != nil || !in {
		return team.Standing{}, err
	}
	return s.standing(ctx, tenant, user, m)
}

// inside reports whether Ahoy lets the person be in the team, whatever the
// identity provider says.
func (s *Service) inside(ctx context.Context, tenant identity.TenantID, user identity.UserID) (team.Member, bool, error) {
	m, err := s.member(ctx, tenant, user)
	if err != nil || m.Out() {
		return m, false, err
	}
	shut, err := s.shut(ctx, m, tenant)
	return m, err == nil && !shut, err
}

// IsGuest implements team.Guests. Whoever has not arrived is what the identity
// provider says.
func (s *Service) IsGuest(ctx context.Context, tenant identity.TenantID, user identity.UserID) (bool, error) {
	m, err := s.member(ctx, tenant, user)
	if err != nil {
		return false, err
	}
	if m.Out() {
		return true, nil
	}
	if !m.JoinedAt.IsZero() {
		return m.Guest, nil
	}
	standing, err := s.standing(ctx, tenant, user, m)
	return standing.Guest(), err
}

// Guests implements team.Guests.
func (s *Service) Guests(ctx context.Context, tenant identity.TenantID) ([]identity.UserID, error) {
	return s.repo.Guests(ctx, tenant)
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
	standing, err := s.standing(ctx, t.Tenant, visitor.User, m)
	if err != nil {
		return team.Place{}, err
	}
	if !standing.Active {
		return team.Place{}, team.ErrNoTeam()
	}
	if m.JoinedAt.IsZero() {
		if err := s.arrive(ctx, t, visitor, standing.Guest()); err != nil {
			return team.Place{}, err
		}
	}
	return team.Place{Team: t, Standing: standing}, nil
}

// Admit implements team.Places.
func (s *Service) Admit(ctx context.Context, tenant identity.TenantID, user identity.UserID) (team.Admission, error) {
	m, err := s.member(ctx, tenant, user)
	if err != nil {
		return team.Admission{}, err
	}
	if m.Out() {
		return team.Admission{}, team.ErrNoTeam()
	}
	if shut, err := s.shut(ctx, m, tenant); err != nil {
		return team.Admission{}, err
	} else if shut {
		return team.Admission{}, team.ErrNoTeam()
	}
	t, err := s.repo.Get(ctx, tenant)
	return team.Admission{Team: t, RoleChanged: m.RoleChangedAt != nil && s.now().Sub(*m.RoleChangedAt) < tokensLast}, err
}

// shut reports whether the pause keeps someone out: who had arrived stays in.
func (s *Service) shut(ctx context.Context, m team.Member, tenant identity.TenantID) (bool, error) {
	if !m.JoinedAt.IsZero() {
		return false, nil
	}
	door, err := s.repo.Door(ctx, tenant)
	return door.Paused, err
}

// HasLeft implements team.Places.
func (s *Service) HasLeft(ctx context.Context, tenant identity.TenantID, user identity.UserID) (bool, error) {
	m, err := s.member(ctx, tenant, user)
	return m.Out(), err
}

// Mine implements team.Places.
func (s *Service) Mine(ctx context.Context, user identity.UserID) ([]team.Team, error) {
	return s.repo.ListByUser(ctx, user)
}

// arrive records someone who enters a team for the first time.
func (s *Service) arrive(ctx context.Context, t team.Team, visitor team.Visitor, guest bool) error {
	s.mu.Lock()
	delete(s.staff, t.Tenant)
	s.mu.Unlock()
	now := s.now().UTC()
	return s.alter(ctx, t.Tenant, func(ctx context.Context, t team.Team) error {
		if err := s.open(ctx, t.Tenant); err != nil {
			return err
		}
		if m, err := s.member(ctx, t.Tenant, visitor.User); err != nil {
			return err
		} else if m.Out() { // taken out in the meantime
			return team.ErrNoTeam()
		}
		return s.enterTeam(ctx, t, visitor, now, guest)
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

func (s *Service) standing(ctx context.Context, tenant identity.TenantID, user identity.UserID, m team.Member) (team.Standing, error) {
	key := seat{tenant, user}
	s.mu.Lock()
	known, ok := s.standings[key]
	s.mu.Unlock()
	asked := s.now()
	if ok && known.serves(m, asked) {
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
	s.standings[key] = remembered{standing: standing, asked: asked}
	return standing, nil
}

func (s *Service) forget(tenant identity.TenantID, user identity.UserID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.standings, seat{tenant, user})
	delete(s.creators, user)
	delete(s.staff, tenant)
}
