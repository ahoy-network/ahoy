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

// guest adds someone who is one from the start.
func (s staffed) guest(t *testing.T) identity.UserID {
	t.Helper()
	u := identity.NewUserID()
	s.directory.Add(u)
	s.directory.Give(u, permission.RoleGuest)
	if err := s.svc.Join(t.Context(), s.team.Tenant, u, start); err != nil {
		t.Fatal(err)
	}
	s.events.Reset()
	return u
}

func (s staffed) isGuest(t *testing.T, user identity.UserID) bool {
	t.Helper()
	is, err := s.svc.IsGuest(t.Context(), s.team.Tenant, user)
	if err != nil {
		t.Fatal(err)
	}
	return is
}

func TestWhoIsAGuest(t *testing.T) {
	s := staff(t)
	gus := s.guest(t)
	waiting, coming, stranger := identity.NewUserID(), identity.NewUserID(), identity.NewUserID()
	s.directory.Add(waiting)
	s.directory.Give(waiting, permission.RoleGuest)
	s.directory.Add(coming)
	for name, tc := range map[string]struct {
		user identity.UserID
		want bool
	}{
		"the owner": {s.owner, false}, "a member": {s.member, false}, "a guest": {gus, true},
		"a guest who has not arrived": {waiting, true}, "a member who has not arrived": {coming, false}, "someone outside": {stranger, true},
	} {
		if got := s.isGuest(t, tc.user); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	s.directory.Fail(errx.External("down"))
	if !s.isGuest(t, gus) || s.isGuest(t, s.member) {
		t.Fatal("who arrived must not need the provider")
	}
	if _, err := s.svc.IsGuest(t.Context(), s.team.Tenant, identity.NewUserID()); err == nil {
		t.Fatal("not knowing must be an error")
	}
	s.directory.Fail(nil)
	if all, err := s.svc.Guests(t.Context(), s.team.Tenant); err != nil || !slices.Equal(all, []identity.UserID{gus}) {
		t.Fatalf("%v %v", all, err)
	}
}

func TestBecomingAGuestAndBack(t *testing.T) {
	s := staff(t)
	change := func(role string) {
		t.Helper()
		if err := s.svc.ChangeRole(t.Context(), s.team.Tenant, s.admin, s.member, team.ChangeRole{Role: role}); err != nil {
			t.Fatal(err)
		}
	}
	change(permission.RoleGuest)
	if !s.isGuest(t, s.member) || s.roles(t)[s.member] != permission.RoleGuest {
		t.Fatal("they are not a guest")
	}
	change(permission.RoleMember)
	if s.isGuest(t, s.member) || s.roles(t)[s.member] != permission.RoleMember {
		t.Fatal("they are still a guest")
	}
}

func TestSigningInLearnsOfARoleChangedElsewhere(t *testing.T) {
	s := staff(t)
	signIn := func() {
		t.Helper()
		if err := s.svc.Join(t.Context(), s.team.Tenant, s.member, start.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	s.directory.Give(s.member, permission.RoleGuest)
	signIn()
	if !s.isGuest(t, s.member) {
		t.Fatal("they are a guest in the identity provider")
	}
	s.directory.Give(s.member, permission.RoleMember)
	signIn()
	if s.isGuest(t, s.member) {
		t.Fatal("they are a member again")
	}
}

func TestAGuestInvitesNobody(t *testing.T) {
	s := staff(t)
	gus := s.guest(t)
	if _, err := s.svc.InviteByLink(t.Context(), s.team.Tenant, gus, team.InviteByLink{Days: 7}); !isType(err, errx.TypeAuthorization) {
		t.Fatalf("a link: %v", err)
	}
	if _, err := s.svc.InviteByEmail(t.Context(), s.team.Tenant, gus, team.InviteByEmail{Email: "x@acme.test"}); !isType(err, errx.TypeAuthorization) {
		t.Fatalf("an email: %v", err)
	}
}

func TestOnlyAGuestIsReleased(t *testing.T) {
	s := staff(t)
	gus := s.guest(t)
	release := func(u identity.UserID) {
		t.Helper()
		if err := s.svc.Release(t.Context(), s.team.Tenant, s.admin, u, start.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	release(s.member)
	release(identity.NewUserID())
	if len(s.events.Types()) != 0 {
		t.Fatalf("events: %v", s.events.Types())
	}
	for range 2 {
		release(gus)
	}
	if left, err := s.svc.HasLeft(t.Context(), s.team.Tenant, gus); err != nil || !left {
		t.Fatalf("%v %v", left, err)
	}
	if types := s.events.Types(); !slices.Equal(types, []string{team.EventLeft}) {
		t.Fatalf("events: %v", types)
	}
	if _, in := s.roles(t)[gus]; in {
		t.Fatal("the provider still has them")
	}
}

func TestAGuestWhoCameBackIsNotReleasedByWhatHappenedBefore(t *testing.T) {
	s := staff(t)
	gus := s.guest(t)
	if err := s.svc.Release(t.Context(), s.team.Tenant, s.admin, gus, start.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if left, err := s.svc.HasLeft(t.Context(), s.team.Tenant, gus); err != nil || left {
		t.Fatalf("%v %v", left, err)
	}
}

func TestWhileIsForWhoHasNotLeft(t *testing.T) {
	s := staff(t)
	gus := s.guest(t)
	ran := func(tenant identity.TenantID, user identity.UserID) bool {
		t.Helper()
		did := false
		if err := s.svc.While(t.Context(), tenant, user, func(context.Context) error { did = true; return nil }); err != nil {
			t.Fatal(err)
		}
		return did
	}
	if !ran(s.team.Tenant, gus) || !ran(s.team.Tenant, identity.NewUserID()) {
		t.Fatal("whoever is in, or has not arrived yet")
	}
	if err := s.svc.Expel(t.Context(), s.team.Tenant, s.admin, gus); err != nil {
		t.Fatal(err)
	}
	if ran(s.team.Tenant, gus) || ran(identity.NewTenantID(), gus) {
		t.Fatal("ran for someone who left, or in a team that is gone")
	}
}

func TestAChannelInvitesAsAMemberOrAsAGuest(t *testing.T) {
	s := staff(t)
	invite := func(email string, guest bool) (team.Invited, error) {
		return s.svc.Invite(t.Context(), s.team.Tenant, email, guest)
	}
	if got, err := invite("gus@agency.test", true); err != nil || got.Role != permission.RoleGuest {
		t.Fatalf("%+v %v", got, err)
	}
	if got, err := invite("gus@agency.test", true); err != nil || got.Delivery != team.DeliveryPending {
		t.Fatalf("another channel shares it: %+v %v", got, err)
	}
	if _, err := invite("gus@agency.test", false); !isType(err, errx.TypeConflict) {
		t.Fatalf("the invitation makes them a guest: %v", err)
	}
	if _, err := s.svc.InviteByEmail(t.Context(), s.team.Tenant, s.admin, team.InviteByEmail{Email: "gus@agency.test"}); !isType(err, errx.TypeConflict) {
		t.Fatalf("and the server cannot use it for a member: %v", err)
	}
}
