package teamsvc_test

import (
	"context"
	"errors"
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
	svc       *teamsvc.Service
	directory *teamfake.Directory
	events    *eventtest.Recorder
	now       time.Time
	ann       identity.UserID
}

func setup(t *testing.T) *env {
	t.Helper()
	e := &env{now: start, ann: identity.NewUserID(), events: &eventtest.Recorder{}}
	e.directory = teamfake.New(e.ann)
	e.svc = teamsvc.New(teammem.New(), e.directory, txn.Inline{}, e.events).WithClock(func() time.Time { return e.now })
	return e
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
	tm.Name, tm.Organization = "Acme Labs", identity.NewOrganizationID()
	for range 2 {
		got, err := e.svc.Ensure(context.Background(), tm)
		if err != nil || got.Slug != "acme" || got.Name != "Acme Labs" || got.Organization != tm.Organization {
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
	if err := e.svc.Leave(ctx, acme.Tenant, e.ann, start.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	// The provider still answers that the person is in it.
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
	if got := e.events.Types(); len(got) != 1 || got[0] != team.EventEntered {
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
