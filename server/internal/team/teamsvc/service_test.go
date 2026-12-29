package teamsvc_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teamfake"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teammem"
	"github.com/ahoy-network/ahoy/server/internal/team/teamsvc"
	"github.com/ahoy-network/ahoy/server/internal/txn"
)

var start = time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC)

type env struct {
	enrollment *enrollment
	svc        *teamsvc.Service
	directory  *teamfake.Directory
	events     *eventtest.Recorder
	now        time.Time
	ann        identity.UserID
	first      identity.TenantID
	refuse     error // from founders
}

func setup(t *testing.T) *env {
	t.Helper()
	e := &env{now: start, ann: identity.NewUserID(), events: &eventtest.Recorder{}, enrollment: &enrollment{}}
	e.directory = teamfake.New(e.ann)
	e.first = identity.NewTenantID()
	e.svc = teamsvc.New(teamsvc.Deps{
		Store: teammem.New(), Directory: e.directory, Enrollment: e.enrollment, Recruitment: e.directory, Founders: e, Tx: txn.Inline{}, Events: e.events, First: e.first,
	}).WithClock(func() time.Time { return e.now })
	return e
}

// Allow implements platform.Founders.
func (e *env) Allow(context.Context, identity.UserID) error { return e.refuse }

type enrollment struct{ team.Accepted }

func (e *enrollment) Preview(context.Context, string) (team.Preview, error) {
	return team.Preview{Organization: e.Organization}, nil
}

func (e *enrollment) Accept(context.Context, team.Acceptance) (team.Accepted, error) {
	return e.Accepted, nil
}

func (e *env) ensure(t *testing.T, name string) team.Team {
	t.Helper()
	tm, err := e.svc.Ensure(context.Background(), team.Team{
		Tenant: identity.NewTenantID(), Organization: identity.NewOrganizationID(), Name: name, CreatedAt: start,
	})
	if err != nil {
		t.Fatal(err)
	}
	return tm
}

func isType(err error, want errx.Type) bool {
	var ex *errx.Error
	return errors.As(err, &ex) && ex.Type == want
}

func TestEnsureGivesEachTeamItsAddress(t *testing.T) {
	e := setup(t)
	long := strings.Repeat("a", 60)
	for _, c := range []struct{ name, slug string }{
		{"Métrica Perú", "metrica-peru"},
		{" metrica  peru ", "metrica-peru-2"},
		{"日本", "server"},
		{long, long[:40]},
		{long, long[:38] + "-2"},
	} {
		if got := e.ensure(t, c.name); got.Slug != c.slug {
			t.Errorf("%q: got %q, want %q", c.name, got.Slug, c.slug)
		}
	}
}

func TestEnsureAgainKeepsTheAddress(t *testing.T) {
	e := setup(t)
	tm := e.ensure(t, "Acme")
	tm.Organization = identity.NewOrganizationID()
	renamed := tm
	renamed.Name = "Acme Labs" // the configuration's: the team has its own by now
	for range 2 {
		got, err := e.svc.Ensure(context.Background(), renamed)
		if err != nil || got.Slug != "acme" || got.Name != "Acme" || got.Organization != tm.Organization {
			t.Fatalf("%+v %v", got, err)
		}
	}
	if _, err := e.svc.Ensure(context.Background(), team.Team{Name: "x"}); !isType(err, errx.TypeValidation) {
		t.Fatalf("a team without ids: %v", err)
	}
}

func TestEnter(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	acme := e.ensure(t, "Acme")

	place, err := e.svc.Enter(ctx, team.Visitor{User: e.ann, Name: "Ann"}, "acme")
	if err != nil || place.Tenant != acme.Tenant || !place.Standing.Has(permission.RoomRead) {
		t.Fatalf("%+v %v", place, err)
	}
	_, outsider := e.svc.Enter(ctx, team.Visitor{User: identity.NewUserID()}, "acme")
	_, unknown := e.svc.Enter(ctx, team.Visitor{User: e.ann, Name: "Ann"}, "nothing")
	if !isType(outsider, errx.TypeNotFound) || !isType(unknown, errx.TypeNotFound) || outsider.Error() != unknown.Error() {
		t.Fatalf("an outsider can tell that the team exists: %v / %v", outsider, unknown)
	}
}

func TestTheProviderIsAskedOnceAMinute(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	e.ensure(t, "Acme")
	if _, err := e.svc.Enter(ctx, team.Visitor{User: e.ann, Name: "Ann"}, "acme"); err != nil {
		t.Fatal(err)
	}
	down := errx.External("down")
	e.directory.Fail(down)
	e.now = start.Add(59 * time.Second)
	if _, err := e.svc.Enter(ctx, team.Visitor{User: e.ann, Name: "Ann"}, "acme"); err != nil {
		t.Fatalf("asked again: %v", err)
	}
	e.now = start.Add(time.Minute)
	if _, err := e.svc.Enter(ctx, team.Visitor{User: e.ann, Name: "Ann"}, "acme"); !errors.Is(err, down) {
		t.Fatalf("an unknown answer must refuse: %v", err)
	}
	e.directory.Fail(nil)
	e.directory.Remove(e.ann)
	if _, err := e.svc.Enter(ctx, team.Visitor{User: e.ann, Name: "Ann"}, "acme"); !isType(err, errx.TypeNotFound) {
		t.Fatalf("the provider took the person out: %v", err)
	}
}

func TestAgentsAskTheProviderOnceAMinute(t *testing.T) {
	ctx := context.Background()
	s := staff(t)
	may := func(who identity.UserID, p permission.Permission) bool {
		t.Helper()
		got, err := s.svc.Recent(ctx, s.team.Tenant, who)
		if err != nil {
			t.Fatal(err)
		}
		return got.Has(p)
	}
	if !may(s.member, permission.MessageSend) || may(s.member, permission.AdminAccess) {
		t.Fatal("a member")
	}
	down := errx.External("down")
	s.directory.Fail(down)
	if !may(s.member, permission.MessageSend) {
		t.Fatal("asked again within the minute")
	}
	if _, err := s.svc.Standing(ctx, s.team.Tenant, s.member); !errors.Is(err, down) {
		t.Fatalf("Standing must ask each time: %v", err)
	}
	s.directory.Fail(nil)

	if err := s.svc.ChangeRole(ctx, s.team.Tenant, s.owner, s.member, team.ChangeRole{Role: permission.RoleAdmin}); err != nil {
		t.Fatal(err)
	}
	if !may(s.member, permission.AdminAccess) {
		t.Fatal("a role changed in Ahoy counts at once")
	}
	s.directory.Fail(down)
	if _, err := s.svc.Recent(ctx, s.team.Tenant, s.member); !errors.Is(err, down) {
		t.Fatalf("an answer from around a change of role was kept: %v", err)
	}
	s.directory.Fail(nil)

	if err := s.svc.Expel(ctx, s.team.Tenant, s.owner, s.member); err != nil {
		t.Fatal(err)
	}
	if may(s.member, permission.MessageSend) {
		t.Fatal("whoever was taken out is out at once")
	}
}

func TestLeavingClosesTheDoorAtOnce(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	acme, labs := e.ensure(t, "Acme"), e.ensure(t, "Labs")
	for _, tm := range []team.Team{acme, labs} {
		if err := e.svc.Join(ctx, tm.Tenant, e.ann, start); err != nil {
			t.Fatal(err)
		}
		if _, err := e.svc.Enter(ctx, team.Visitor{User: e.ann, Name: "Ann"}, tm.Slug); err != nil {
			t.Fatal(err)
		}
	}
	e.directory.Add(identity.NewUserID())
	if err := e.svc.Leave(ctx, acme.Tenant, e.ann, team.Leave{}); err != nil {
		t.Fatal(err)
	}
	e.directory.Add(e.ann) // as in the other team; the provider may be late, too
	if _, err := e.svc.Enter(ctx, team.Visitor{User: e.ann, Name: "Ann"}, "acme"); !isType(err, errx.TypeNotFound) {
		t.Fatalf("enter: %v", err)
	}
	if _, err := e.svc.Admit(ctx, acme.Tenant, e.ann); !isType(err, errx.TypeNotFound) {
		t.Fatalf("admit: %v", err)
	}
	if got, err := e.svc.Admit(ctx, labs.Tenant, e.ann); err != nil || got.Slug != "labs" {
		t.Fatalf("the other team: %+v %v", got, err)
	}
	if got, err := e.svc.Standing(ctx, acme.Tenant, e.ann); err != nil || got.Active {
		t.Fatalf("standing, which agents are checked with: %+v %v", got, err)
	}
	if mine, err := e.svc.Mine(ctx, e.ann); err != nil || len(mine) != 1 || mine[0].Slug != "labs" {
		t.Fatalf("mine: %+v %v", mine, err)
	}
}

func TestTheFirstTimeInATeamIsToldOnce(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	e.ensure(t, "Acme")
	for range 2 {
		if _, err := e.svc.Enter(ctx, team.Visitor{User: e.ann}, "acme"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.svc.Enter(ctx, team.Visitor{User: identity.NewUserID()}, "acme"); err == nil {
		t.Fatal("a stranger entered")
	}
	if got := e.events.Types(); !slices.Equal(got, []string{team.EventEntered, team.EventArrived}) {
		t.Fatalf("events: %v", got)
	}
	if mine, err := e.svc.Mine(ctx, e.ann); err != nil || len(mine) != 1 {
		t.Fatalf("mine: %+v %v", mine, err)
	}
}

func TestResolve(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	acme, labs := e.ensure(t, "Acme"), e.ensure(t, "Labs")
	for _, tm := range []team.Team{acme, labs} {
		if got, err := e.svc.Resolve(ctx, tm.Organization); err != nil || got.ID != tm.Tenant || got.Name != tm.Name {
			t.Errorf("%s: %+v %v", tm.Name, got, err)
		}
	}
	if _, err := e.svc.Resolve(ctx, identity.NewOrganizationID()); !isType(err, errx.TypeNotFound) {
		t.Fatalf("an organization that is no team: %v", err)
	}
}
