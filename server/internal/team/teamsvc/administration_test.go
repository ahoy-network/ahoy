package teamsvc_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/team"
)

// staffed is a team with an owner, an administrator, and a member.
type staffed struct {
	*env
	team                 team.Team
	owner, admin, member identity.UserID
}

func staff(t *testing.T) staffed {
	t.Helper()
	e := setup(t)
	s := staffed{env: e, team: e.ensure(t, "Acme"), owner: e.ann, admin: identity.NewUserID(), member: identity.NewUserID()}
	e.directory.Add(s.admin)
	e.directory.Add(s.member)
	e.directory.Give(s.owner, permission.RoleOwner)
	e.directory.Give(s.admin, permission.RoleAdmin)
	for _, u := range []identity.UserID{s.owner, s.admin, s.member} {
		if err := e.svc.Join(context.Background(), s.team.Tenant, u, start); err != nil {
			t.Fatal(err)
		}
	}
	e.events.Reset()
	return s
}

func (s staffed) roles(t *testing.T) map[identity.UserID]string {
	t.Helper()
	all, err := s.svc.Colleagues(context.Background(), s.team.Tenant)
	if err != nil {
		t.Fatal(err)
	}
	out := map[identity.UserID]string{}
	for _, c := range all {
		out[c.User] = c.Role
	}
	return out
}

func TestCreateMakesTheFounderItsOwner(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	e.ensure(t, "Labs")
	got, err := e.svc.Create(ctx, team.Visitor{User: e.ann, Name: "Ann"}, team.Create{Name: " Labs "})
	if err != nil || got.Name != "Labs" || got.Slug != "labs-2" {
		t.Fatalf("%+v %v", got, err)
	}
	if mine, err := e.svc.Mine(ctx, e.ann); err != nil || len(mine) != 1 || mine[0] != got {
		t.Fatalf("mine: %+v %v", mine, err)
	}
	if types := e.events.Types(); !slices.Equal(types, []string{team.EventCreated, team.EventEntered}) {
		t.Fatalf("events: %v", types)
	}
	if _, err := e.svc.Create(ctx, team.Visitor{User: e.ann}, team.Create{Name: " "}); !isType(err, errx.TypeValidation) {
		t.Fatalf("without a name: %v", err)
	}
}

func TestNoOrganizationIsLeftBehind(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	e.events.Err = errx.Internal("down")
	if _, err := e.svc.Create(ctx, team.Visitor{User: e.ann}, team.Create{Name: "Labs"}); err == nil || len(e.directory.Closed()) != 1 {
		t.Fatalf("%v, closed %v", err, e.directory.Closed())
	}
}

func TestWhoMayCreate(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	if may, err := e.svc.MayCreate(ctx, e.ann); err != nil || !may {
		t.Fatalf("%v %v", may, err)
	}
	e.refuse = errx.Forbidden("no")
	if may, err := e.svc.MayCreate(ctx, e.ann); err != nil || !may {
		t.Fatalf("asked again within the minute: %v %v", may, err)
	}
	e.now = e.now.Add(time.Minute)
	if may, err := e.svc.MayCreate(ctx, e.ann); err != nil || may {
		t.Fatalf("refused: %v %v", may, err)
	}
	if _, err := e.svc.Create(ctx, team.Visitor{User: e.ann}, team.Create{Name: "Labs"}); !isType(err, errx.TypeAuthorization) {
		t.Fatalf("create: %v", err)
	}
	e.refuse = errx.External("down")
	e.now = e.now.Add(time.Minute)
	if may, err := e.svc.MayCreate(ctx, e.ann); err == nil || may {
		t.Fatalf("not known: %v %v", may, err)
	}
}

func TestRename(t *testing.T) {
	ctx := context.Background()
	s := staff(t)
	if _, err := s.svc.Rename(ctx, s.team.Tenant, s.member, team.Rename{Name: "Mine"}); !isType(err, errx.TypeAuthorization) {
		t.Fatalf("a member: %v", err)
	}
	for range 2 {
		if got, err := s.svc.Rename(ctx, s.team.Tenant, s.admin, team.Rename{Name: " Acme Labs "}); err != nil || got.Name != "Acme Labs" || got.Slug != "acme" {
			t.Fatalf("%+v %v", got, err)
		}
	}
	if types := s.events.Types(); !slices.Equal(types, []string{team.EventRenamed}) {
		t.Fatalf("events: %v", types)
	}
}

func TestWhoManagesWhom(t *testing.T) {
	ctx := context.Background()
	stranger := identity.NewUserID()
	for name, c := range map[string]struct {
		by, of func(staffed) identity.UserID
		want   errx.Type // empty when allowed
	}{
		"owner, administrator":  {func(s staffed) identity.UserID { return s.owner }, func(s staffed) identity.UserID { return s.admin }, ""},
		"administrator, member": {func(s staffed) identity.UserID { return s.admin }, func(s staffed) identity.UserID { return s.member }, ""},
		"administrator, owner":  {func(s staffed) identity.UserID { return s.admin }, func(s staffed) identity.UserID { return s.owner }, errx.TypeAuthorization},
		"member, administrator": {func(s staffed) identity.UserID { return s.member }, func(s staffed) identity.UserID { return s.admin }, errx.TypeAuthorization},
		"stranger, member":      {func(staffed) identity.UserID { return stranger }, func(s staffed) identity.UserID { return s.member }, errx.TypeAuthorization},
		"owner, stranger":       {func(s staffed) identity.UserID { return s.owner }, func(staffed) identity.UserID { return stranger }, errx.TypeNotFound},
	} {
		for what, do := range map[string]func(s staffed, by, of identity.UserID) error{
			"change role": func(s staffed, by, of identity.UserID) error {
				role := permission.RoleAdmin
				if s.roles(t)[of] == role {
					role = permission.RoleMember
				}
				return s.svc.ChangeRole(ctx, s.team.Tenant, by, of, team.ChangeRole{Role: role})
			},
			"take out": func(s staffed, by, of identity.UserID) error { return s.svc.Expel(ctx, s.team.Tenant, by, of) },
		} {
			s := staff(t)
			err := do(s, c.by(s), c.of(s))
			if (c.want == "" && err != nil) || (c.want != "" && !isType(err, c.want)) {
				t.Errorf("%s, %s: %v", name, what, err)
			}
		}
	}
	s := staff(t)
	if err := s.svc.ChangeRole(ctx, s.team.Tenant, s.owner, s.owner, team.ChangeRole{Role: permission.RoleMember}); !isType(err, errx.TypeAuthorization) {
		t.Errorf("their own role: %v", err)
	}
	if err := s.svc.ChangeRole(ctx, s.team.Tenant, s.owner, s.member, team.ChangeRole{Role: permission.RoleOwner}); !isType(err, errx.TypeValidation) {
		t.Errorf("a second owner: %v", err)
	}
	if err := s.svc.Expel(ctx, s.team.Tenant, s.owner, s.owner); !isType(err, errx.TypeValidation) {
		t.Errorf("themselves: %v", err)
	}
}

func TestANewRoleCountsBeforeTheTokenDoes(t *testing.T) {
	ctx := context.Background()
	s := staff(t)
	visitor := team.Visitor{User: s.admin}
	if place, err := s.svc.Enter(ctx, visitor, "acme"); err != nil || !place.Standing.Has(permission.AdminAccess) {
		t.Fatalf("%+v %v", place, err)
	}
	if err := s.svc.ChangeRole(ctx, s.team.Tenant, s.owner, s.admin, team.ChangeRole{Role: permission.RoleMember}); err != nil {
		t.Fatal(err)
	}
	if place, err := s.svc.Enter(ctx, visitor, "acme"); err != nil || place.Standing.Has(permission.AdminAccess) {
		t.Fatalf("the answer of a moment ago was used: %+v %v", place, err)
	}
	for after, want := range map[time.Duration]bool{0: true, 59 * time.Minute: true, time.Hour: false} {
		s.now = start.Add(after)
		if got, err := s.svc.Admit(ctx, s.team.Tenant, s.admin); err != nil || got.RoleChanged != want {
			t.Errorf("%s later: %+v %v", after, got, err)
		}
	}
}

func TestExpelClosesTheDoorAndReturningOpensIt(t *testing.T) {
	ctx := context.Background()
	s := staff(t)
	if err := s.svc.Expel(ctx, s.team.Tenant, s.admin, s.member); err != nil {
		t.Fatal(err)
	}
	if left, err := s.svc.HasLeft(ctx, s.team.Tenant, s.member); err != nil || !left {
		t.Fatalf("left: %v %v", left, err)
	}
	if _, in := s.roles(t)[s.member]; in {
		t.Fatal("the provider still has them")
	}

	s.directory.Add(s.member)
	s.enrollment.Accepted = team.Accepted{User: s.member, Organization: s.team.Organization}
	for range 2 {
		if err := s.svc.Accept(ctx, team.Acceptance{Token: "tok"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.svc.Enter(ctx, team.Visitor{User: s.member}, "acme"); err != nil {
		t.Fatalf("invited again: %v", err)
	}
	if types := s.events.Types(); !slices.Equal(types, []string{team.EventLeft, team.EventReturned, team.EventArrived}) {
		t.Fatalf("events: %v", types)
	}
}

func TestTheOwnerHandsTheTeamOver(t *testing.T) {
	ctx := context.Background()
	s := staff(t)
	for _, heir := range []identity.UserID{{}, s.owner, identity.NewUserID()} {
		if err := s.svc.Leave(ctx, s.team.Tenant, s.owner, team.Leave{Heir: heir}); !isType(err, errx.TypeValidation) {
			t.Fatalf("heir %s: %v", heir, err)
		}
	}
	if err := s.svc.Leave(ctx, s.team.Tenant, s.owner, team.Leave{Delete: true}); !isType(err, errx.TypeConflict) {
		t.Fatalf("deleting it under the others: %v", err)
	}
	if err := s.svc.Leave(ctx, s.team.Tenant, s.owner, team.Leave{Heir: s.member}); err != nil {
		t.Fatal(err)
	}
	if got := s.roles(t); len(got) != 2 || got[s.member] != permission.RoleOwner {
		t.Fatalf("%v", got)
	}
	if err := s.svc.Leave(ctx, s.team.Tenant, s.admin, team.Leave{}); err != nil {
		t.Fatalf("anyone else just leaves: %v", err)
	}
}

func TestTheLastPersonDeletesTheTeam(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	tm, err := e.svc.Create(ctx, team.Visitor{User: e.ann}, team.Create{Name: "Labs"})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Leave(ctx, tm.Tenant, e.ann, team.Leave{}); !isType(err, errx.TypeConflict) {
		t.Fatalf("without saying so: %v", err)
	}
	if err := e.svc.Leave(ctx, tm.Tenant, e.ann, team.Leave{Delete: true}); err != nil {
		t.Fatal(err)
	}
	if closed := e.directory.Closed(); !slices.Equal(closed, []identity.OrganizationID{tm.Organization}) {
		t.Fatalf("closed: %v", closed)
	}
	if _, err := e.svc.Enter(ctx, team.Visitor{User: e.ann}, tm.Slug); !isType(err, errx.TypeNotFound) {
		t.Fatalf("enter: %v", err)
	}

	first, err := e.svc.Ensure(ctx, team.Team{Tenant: e.first, Organization: identity.NewOrganizationID(), Name: "Home", CreatedAt: start})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Leave(ctx, first.Tenant, e.ann, team.Leave{Delete: true}); !isType(err, errx.TypeBusiness) {
		t.Fatalf("the first team: %v", err)
	}
}

func TestAChangeLeftHalfwayCanBeFinished(t *testing.T) {
	ctx := context.Background()
	s := staff(t)
	// The provider took them out and Ahoy never got to write it.
	s.directory.Remove(s.member)
	s.directory.Remove(s.admin)
	if err := s.svc.Expel(ctx, s.team.Tenant, s.owner, s.member); err != nil {
		t.Fatalf("take out: %v", err)
	}
	if err := s.svc.Leave(ctx, s.team.Tenant, s.admin, team.Leave{}); err != nil {
		t.Fatalf("leave: %v", err)
	}
	for _, u := range []identity.UserID{s.member, s.admin} {
		if left, err := s.svc.HasLeft(ctx, s.team.Tenant, u); err != nil || !left {
			t.Fatalf("%v %v", left, err)
		}
	}
	if err := s.svc.Expel(ctx, s.team.Tenant, s.owner, s.member); !isType(err, errx.TypeNotFound) {
		t.Fatalf("once out: %v", err)
	}
}

func TestWhoIsInATeamIsAskedOnceAMinute(t *testing.T) {
	ctx := context.Background()
	s := staff(t)
	s.roles(t)
	s.directory.Fail(errx.External("down"))
	if got := s.roles(t); len(got) != 3 {
		t.Fatalf("%v", got)
	}
	s.directory.Fail(nil)
	if err := s.svc.ChangeRole(ctx, s.team.Tenant, s.owner, s.member, team.ChangeRole{Role: permission.RoleAdmin}); err != nil {
		t.Fatal(err)
	}
	if got := s.roles(t); got[s.member] != permission.RoleAdmin {
		t.Fatalf("a change must show at once: %v", got)
	}
}

func TestNobodyJoinsADeletedTeam(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	tm, err := e.svc.Create(ctx, team.Visitor{User: e.ann}, team.Create{Name: "Labs"})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Leave(ctx, tm.Tenant, e.ann, team.Leave{Delete: true}); err != nil {
		t.Fatal(err)
	}
	late := identity.NewUserID()
	if err := e.svc.Join(ctx, tm.Tenant, late, start.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if there, err := e.svc.Exists(ctx, tm.Tenant); err != nil || there {
		t.Fatalf("%v %v", there, err)
	}
}

func TestARoleGivenBeforeTheArrivalIsWrittenCounts(t *testing.T) {
	ctx, s, late := t.Context(), staff(t), identity.NewUserID()
	s.directory.Add(late) // signed in, and the event is still on its way
	if err := s.svc.ChangeRole(ctx, s.team.Tenant, s.owner, late, team.ChangeRole{Role: permission.RoleAdmin}); err != nil {
		t.Fatal(err)
	}
	check := func(when string, want bool) {
		t.Helper()
		if got, err := s.svc.Admit(ctx, s.team.Tenant, late); err != nil || got.RoleChanged != want {
			t.Fatalf("%s: %+v %v", when, got, err)
		}
	}
	check("before", true)
	if err := s.svc.Join(ctx, s.team.Tenant, late, s.now); err != nil {
		t.Fatal(err)
	}
	check("after", true)
	s.now = s.now.Add(2 * time.Hour)
	check("once their token expired", false)
}
