package teamsvc_test

import (
	"context"
	"slices"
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

const bobs = "bob@acme.test"

// inviting is a team whose identity provider gives and takes invitations. Bob
// has an account and is in no team.
type inviting struct {
	svc                       *teamsvc.Service
	idp                       *teamfake.Directory
	events                    *eventtest.Recorder
	now                       time.Time
	team                      team.Team
	owner, admin, member, bob identity.UserID
}

func invitingTeam(t *testing.T) *inviting {
	t.Helper()
	ctx := t.Context()
	s := &inviting{
		events: &eventtest.Recorder{}, now: time.Now().UTC().Truncate(time.Microsecond),
		owner: identity.NewUserID(), admin: identity.NewUserID(), member: identity.NewUserID(), bob: identity.NewUserID(),
	}
	s.idp = teamfake.New(s.owner, s.admin, s.member)
	s.idp.Give(s.owner, permission.RoleOwner)
	s.idp.Give(s.admin, permission.RoleAdmin)
	s.idp.Register(s.bob, bobs)
	s.svc = teamsvc.New(teamsvc.Deps{
		Store: teammem.New(), Directory: s.idp, Enrollment: s.idp, Recruitment: s.idp, Tx: txn.Inline{}, Events: s.events,
	}).WithClock(func() time.Time { return s.now })
	var err error
	s.team, err = s.svc.Ensure(ctx, team.Team{Tenant: identity.NewTenantID(), Organization: identity.NewOrganizationID(), Name: "Acme", CreatedAt: s.now})
	if err != nil {
		t.Fatal(err)
	}
	s.idp.Organization(s.team.Organization)
	for _, u := range []identity.UserID{s.owner, s.admin, s.member} {
		if err := s.svc.Join(ctx, s.team.Tenant, u, s.now); err != nil {
			t.Fatal(err)
		}
	}
	s.now = s.now.Add(time.Second)
	return s
}

func (s *inviting) visitor() team.Visitor { return team.Visitor{User: s.bob, Name: "Bob", Email: bobs} }

func (s *inviting) door(t *testing.T, d team.Door) {
	t.Helper()
	if err := s.svc.SetDoor(t.Context(), s.team.Tenant, s.owner, d); err != nil {
		t.Fatal(err)
	}
}

func (s *inviting) link(t *testing.T, uses int, rooms ...identity.RoomID) team.IssuedInvitation {
	t.Helper()
	i, err := s.svc.InviteByLink(t.Context(), s.team.Tenant, s.admin, team.InviteByLink{MaxUses: uses, Rooms: rooms})
	if err != nil {
		t.Fatal(err)
	}
	return i
}

func (s *inviting) email(t *testing.T, by identity.UserID, input team.InviteByEmail) team.IssuedInvitation {
	t.Helper()
	i, err := s.svc.InviteByEmail(t.Context(), s.team.Tenant, by, input)
	if err != nil {
		t.Fatal(err)
	}
	return i
}

func (s *inviting) in(t *testing.T, user identity.UserID) bool {
	t.Helper()
	st, err := s.svc.Standing(t.Context(), s.team.Tenant, user)
	if err != nil {
		t.Fatal(err)
	}
	return st.Active
}

func (s *inviting) count(typ string) int {
	n := 0
	for _, x := range s.events.Types() {
		if x == typ {
			n++
		}
	}
	return n
}

func TestWhoMayInvite(t *testing.T) {
	type may struct{ email, link errx.Type } // empty when allowed
	no, yes := errx.TypeAuthorization, errx.Type("")
	for policy, want := range map[team.InvitePolicy]map[string]may{
		team.InviteEveryone: {"admin": {yes, yes}, "member": {yes, yes}, "stranger": {errx.TypeNotFound, errx.TypeNotFound}},
		team.InviteApproval: {"admin": {yes, yes}, "member": {yes, no}, "stranger": {errx.TypeNotFound, errx.TypeNotFound}},
		team.InviteAdmins:   {"admin": {yes, yes}, "member": {no, no}, "stranger": {errx.TypeNotFound, errx.TypeNotFound}},
	} {
		for who, m := range want {
			t.Run(string(policy)+" "+who, func(t *testing.T) {
				s := invitingTeam(t)
				s.door(t, team.Door{Policy: policy})
				by := map[string]identity.UserID{"admin": s.admin, "member": s.member, "stranger": s.bob}[who]
				check := func(what string, err error, want errx.Type) {
					t.Helper()
					if (want == "" && err != nil) || (want != "" && !isType(err, want)) {
						t.Errorf("%s: %v, want %q", what, err, want)
					}
				}
				made, err := s.svc.InviteByEmail(t.Context(), s.team.Tenant, by, team.InviteByEmail{Email: bobs})
				check("email", err, m.email)
				proposes := who == "member" && policy == team.InviteApproval
				if err == nil && (made.State == team.InvitationProposed) != proposes {
					t.Errorf("state %s", made.State)
				}
				if s.idp.Pending(bobs) != (err == nil && !proposes) {
					t.Errorf("the identity provider was asked: %v", s.idp.Pending(bobs))
				}
				_, err = s.svc.InviteByLink(t.Context(), s.team.Tenant, by, team.InviteByLink{})
				check("link", err, m.link)
			})
		}
	}
}

func TestOnlyAdministratorsDecideTheDoorAndTheRole(t *testing.T) {
	ctx, s := t.Context(), invitingTeam(t)
	if err := s.svc.SetDoor(ctx, s.team.Tenant, s.member, team.Door{Policy: team.InviteEveryone}); !isType(err, errx.TypeAuthorization) {
		t.Fatalf("a member: %v", err)
	}
	if err := s.svc.SetDoor(ctx, s.team.Tenant, s.admin, team.Door{Policy: "anyone"}); !isType(err, errx.TypeValidation) {
		t.Fatalf("an unknown policy: %v", err)
	}
	s.door(t, team.Door{Policy: team.InviteEveryone})
	input := team.InviteByEmail{Email: bobs, Role: permission.RoleAdmin}
	if _, err := s.svc.InviteByEmail(ctx, s.team.Tenant, s.member, input); !isType(err, errx.TypeAuthorization) {
		t.Fatalf("a member invites an administrator: %v", err)
	}
	if got := s.email(t, s.admin, input); got.Role != permission.RoleAdmin || got.Token == "" {
		t.Fatalf("%+v", got)
	}
}

func TestAProposalWaitsForAnAdministrator(t *testing.T) {
	ctx, s := t.Context(), invitingTeam(t)
	p := s.email(t, s.member, team.InviteByEmail{Email: " Bob@Acme.test ", Note: " joins sales "})
	if p.State != team.InvitationProposed || p.Email != bobs || p.Note != "joins sales" || p.Token != "" {
		t.Fatalf("%+v", p)
	}
	if _, err := s.svc.InviteByEmail(ctx, s.team.Tenant, s.member, team.InviteByEmail{Email: bobs}); !isType(err, errx.TypeConflict) {
		t.Fatalf("proposed twice: %v", err)
	}
	if _, err := s.svc.Decide(ctx, s.team.Tenant, s.member, p.ID, true); !isType(err, errx.TypeAuthorization) {
		t.Fatalf("whoever proposed it: %v", err)
	}
	for who, want := range map[identity.UserID]int{s.admin: 1, s.owner: 1, s.member: 0} {
		if n, err := s.svc.ToDecide(ctx, s.team.Tenant, who); err != nil || n != want {
			t.Errorf("to decide: %d %v, want %d", n, err, want)
		}
	}
	done, err := s.svc.Decide(ctx, s.team.Tenant, s.admin, p.ID, true)
	if err != nil || done.State != team.InvitationOpen || done.Token == "" || done.DecidedBy != s.admin || !s.idp.Pending(bobs) {
		t.Fatalf("%+v %v", done, err)
	}
	if again, err := s.svc.Decide(ctx, s.team.Tenant, s.owner, p.ID, true); err != nil || again.Token != "" {
		t.Fatalf("the same again: %+v %v", again, err)
	}
	if _, err := s.svc.Decide(ctx, s.team.Tenant, s.owner, p.ID, false); !isType(err, errx.TypeConflict) {
		t.Fatalf("the opposite: %v", err)
	}
	if n := s.count(team.EventInvitationDecided); n != 1 {
		t.Fatalf("%d decisions", n)
	}
}

func TestWhoeverProposedSeesThatItWasDeclined(t *testing.T) {
	ctx, s := t.Context(), invitingTeam(t)
	p := s.email(t, s.member, team.InviteByEmail{Email: bobs})
	if _, err := s.svc.Decide(ctx, s.team.Tenant, s.admin, p.ID, false); err != nil {
		t.Fatal(err)
	}
	seen := func(by identity.UserID) int {
		t.Helper()
		got, err := s.svc.Pending(ctx, s.team.Tenant, by)
		if err != nil {
			t.Fatal(err)
		}
		return len(got)
	}
	if seen(s.member) != 1 || seen(s.admin) != 0 || s.idp.Pending(bobs) {
		t.Fatalf("member %d, administrator %d, invited %v", seen(s.member), seen(s.admin), s.idp.Pending(bobs))
	}
	s.email(t, s.member, team.InviteByEmail{Email: bobs}) // they may propose again
	s.now = s.now.Add(31 * 24 * time.Hour)
	if seen(s.member) != 1 {
		t.Fatalf("an old one stays: %d", seen(s.member))
	}
}

func TestPendingAreYourOwnUnlessYouAdminister(t *testing.T) {
	ctx, s := t.Context(), invitingTeam(t)
	s.link(t, 1)
	mine := s.email(t, s.member, team.InviteByEmail{Email: bobs})
	if got, err := s.svc.Pending(ctx, s.team.Tenant, s.member); err != nil || len(got) != 1 || got[0].ID != mine.ID {
		t.Fatalf("%+v %v", got, err)
	}
	all, err := s.svc.Pending(ctx, s.team.Tenant, s.owner)
	if err != nil || len(all) != 2 {
		t.Fatalf("%+v %v", all, err)
	}
	for _, i := range all {
		if i.Kind == team.InvitationLink {
			if err := s.svc.Withdraw(ctx, s.team.Tenant, s.member, i.ID); !isType(err, errx.TypeNotFound) {
				t.Fatalf("of someone else: %v", err)
			}
		}
	}
	if err := s.svc.Withdraw(ctx, s.team.Tenant, s.member, mine.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := s.svc.Pending(ctx, s.team.Tenant, s.member); err != nil || len(got) != 0 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestNothingIsLeftInvitedWhenItFails(t *testing.T) {
	s := invitingTeam(t)
	s.events.Err = errx.Internal("down")
	if _, err := s.svc.InviteByEmail(t.Context(), s.team.Tenant, s.admin, team.InviteByEmail{Email: bobs}); err == nil || s.idp.Pending(bobs) {
		t.Fatalf("%v, invited %v", err, s.idp.Pending(bobs))
	}
}

func TestInvitingSomeoneTwice(t *testing.T) {
	ctx, s := t.Context(), invitingTeam(t)
	first := s.email(t, s.admin, team.InviteByEmail{Email: bobs})
	if _, err := s.svc.InviteByEmail(ctx, s.team.Tenant, s.admin, team.InviteByEmail{Email: bobs}); !isType(err, errx.TypeConflict) {
		t.Fatalf("still open: %v", err)
	}
	again, err := s.svc.Renew(ctx, s.team.Tenant, s.admin, first.ID)
	if err != nil || again.Token == "" || again.Token == first.Token {
		t.Fatalf("%+v %v", again, err)
	}
	if _, err := s.svc.Preview(ctx, first.Token); !isType(err, errx.TypeNotFound) {
		t.Fatalf("the earlier token works: %v", err)
	}
	if p, err := s.svc.Preview(ctx, again.Token); err != nil || p.Team != "Acme" || p.Tenant != s.team.Tenant {
		t.Fatalf("%+v %v", p, err)
	}
}

func TestJoinByLink(t *testing.T) {
	ctx, s := t.Context(), invitingTeam(t)
	chosen := identity.NewRoomID()
	link := s.link(t, 1, chosen, chosen)
	if len(link.Rooms) != 1 {
		t.Fatalf("rooms: %v", link.Rooms)
	}
	if p, err := s.svc.PreviewLink(ctx, link.Token); err != nil || p.Team != s.team || p.SignUp {
		t.Fatalf("%+v %v", p, err)
	}
	// Whoever is in the team uses nothing of it.
	if _, err := s.svc.JoinByLink(ctx, team.Visitor{User: s.member}, link.Token); err != nil {
		t.Fatal(err)
	}
	if got, err := s.svc.JoinByLink(ctx, s.visitor(), link.Token); err != nil || got.Tenant != s.team.Tenant || !s.in(t, s.bob) {
		t.Fatalf("%+v %v", got, err)
	}
	for _, typ := range []string{team.EventEntered, team.EventArrived, team.EventInvitationUsed} {
		if s.count(typ) == 0 {
			t.Errorf("no %s", typ)
		}
	}
	for name, token := range map[string]string{"used up": link.Token, "unknown": "nothing", "empty": ""} {
		if _, err := s.svc.JoinByLink(ctx, team.Visitor{User: identity.NewUserID()}, token); !isType(err, errx.TypeNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	expired := s.link(t, 5)
	s.now = s.now.Add(8 * 24 * time.Hour)
	if _, err := s.svc.JoinByLink(ctx, team.Visitor{User: identity.NewUserID()}, expired.Token); !isType(err, errx.TypeNotFound) {
		t.Errorf("expired: %v", err)
	}
}

func TestTheTokenOfAnEmailIsNoLink(t *testing.T) {
	s := invitingTeam(t)
	i := s.email(t, s.admin, team.InviteByEmail{Email: "cat@acme.test"})
	if _, err := s.svc.JoinByLink(t.Context(), s.visitor(), i.Token); !isType(err, errx.TypeNotFound) || s.in(t, s.bob) {
		t.Fatalf("%v", err)
	}
}

func TestWhoLeftReturnsWithALinkAndWhoWasTakenOutDoesNot(t *testing.T) {
	ctx, s := t.Context(), invitingTeam(t)
	s.idp.Mail()
	link := s.link(t, 25)
	if _, err := s.svc.JoinByLink(ctx, s.visitor(), link.Token); err != nil {
		t.Fatal(err)
	}
	s.now = s.now.Add(time.Minute)
	if err := s.svc.Leave(ctx, s.team.Tenant, s.bob, team.Leave{}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.JoinByLink(ctx, s.visitor(), link.Token); err != nil || !s.in(t, s.bob) || s.count(team.EventReturned) != 1 {
		t.Fatalf("returns: %v", err)
	}
	s.now = s.now.Add(time.Minute)
	if err := s.svc.Expel(ctx, s.team.Tenant, s.admin, s.bob); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.JoinByLink(ctx, s.visitor(), link.Token); !isType(err, errx.TypeAuthorization) || s.in(t, s.bob) {
		t.Fatalf("taken out: %v", err)
	}
	made := s.email(t, s.admin, team.InviteByEmail{Email: bobs})
	if _, err := s.svc.Answer(ctx, s.visitor(), made.ID, true); err != nil || !s.in(t, s.bob) {
		t.Fatalf("invited again: %v", err)
	}
}

func TestLinksGoWithWhoeverMadeThem(t *testing.T) {
	ctx, s := t.Context(), invitingTeam(t)
	link := s.link(t, 25)
	s.now = s.now.Add(time.Minute)
	if err := s.svc.Expel(ctx, s.team.Tenant, s.owner, s.admin); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.JoinByLink(ctx, s.visitor(), link.Token); !isType(err, errx.TypeNotFound) {
		t.Fatalf("%v", err)
	}
}

func TestSignUpByLink(t *testing.T) {
	ctx, s := t.Context(), invitingTeam(t)
	link := s.link(t, 2)
	input := team.LinkSignup{Token: link.Token, Email: " New@Acme.test "}
	if err := s.svc.SignUpByLink(ctx, input); !isType(err, errx.TypeBusiness) || s.idp.Pending("new@acme.test") {
		t.Fatalf("without email the token would have to be shown: %v", err)
	}
	s.idp.Mail()
	s.now = s.now.Add(time.Minute) // what the identity provider said lasts that long
	if p, err := s.svc.PreviewLink(ctx, link.Token); err != nil || !p.SignUp {
		t.Fatalf("%+v %v", p, err)
	}
	for range 2 { // the second within the minute sends nothing
		if err := s.svc.SignUpByLink(ctx, input); err != nil {
			t.Fatal(err)
		}
	}
	uses := func() int {
		t.Helper()
		all, err := s.svc.Pending(ctx, s.team.Tenant, s.owner)
		if err != nil {
			t.Fatal(err)
		}
		return all[slices.IndexFunc(all, func(i team.Invitation) bool { return i.ID == link.ID })].Uses
	}
	if !s.idp.Pending("new@acme.test") || uses() != 1 {
		t.Fatalf("invited %v, %d uses", s.idp.Pending("new@acme.test"), uses())
	}
	s.now = s.now.Add(2 * time.Minute)
	if err := s.svc.SignUpByLink(ctx, input); err != nil || uses() != 1 {
		t.Fatalf("another email is the same person: %v, %d uses", err, uses())
	}
}

func TestSignUpByLinkTellsNothingAboutAnAddress(t *testing.T) {
	ctx, s := t.Context(), invitingTeam(t)
	s.idp.Mail()
	link := s.link(t, 25)
	if _, err := s.svc.JoinByLink(ctx, s.visitor(), link.Token); err != nil {
		t.Fatal(err)
	}
	s.now = s.now.Add(time.Minute)
	if err := s.svc.SignUpByLink(ctx, team.LinkSignup{Token: link.Token, Email: bobs}); err != nil {
		t.Fatalf("someone in the team: %v", err)
	}
}

func TestReceivedInvitations(t *testing.T) {
	ctx, s := t.Context(), invitingTeam(t)
	made := s.email(t, s.admin, team.InviteByEmail{Email: bobs, Role: permission.RoleAdmin})
	got, err := s.svc.Received(ctx, s.visitor())
	if err != nil || len(got) != 1 || got[0].ID != made.ID || got[0].Team != s.team {
		t.Fatalf("%+v %v", got, err)
	}
	// An address that the identity provider has not confirmed proves nothing.
	impostor := team.Visitor{User: identity.NewUserID(), Email: bobs}
	if got, err := s.svc.Received(ctx, impostor); err != nil || len(got) != 0 {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := s.svc.Answer(ctx, impostor, made.ID, true); !isType(err, errx.TypeNotFound) || s.in(t, impostor.User) {
		t.Fatalf("%v", err)
	}
	if _, err := s.svc.Answer(ctx, s.visitor(), made.ID, true); err != nil || !s.in(t, s.bob) {
		t.Fatalf("%v", err)
	}
	if got, err := s.svc.Received(ctx, s.visitor()); err != nil || len(got) != 0 {
		t.Fatalf("%+v %v", got, err)
	}
	all, err := s.svc.Colleagues(ctx, s.team.Tenant)
	if err != nil || !slices.ContainsFunc(all, func(c team.Colleague) bool { return c.User == s.bob && c.Role == permission.RoleAdmin }) {
		t.Fatalf("without the role: %+v %v", all, err)
	}
}

func TestSayingNoToAnInvitation(t *testing.T) {
	ctx, s := t.Context(), invitingTeam(t)
	made := s.email(t, s.admin, team.InviteByEmail{Email: bobs})
	if _, err := s.svc.Answer(ctx, s.visitor(), made.ID, false); err != nil || s.in(t, s.bob) {
		t.Fatalf("%v", err)
	}
	if got, err := s.svc.Pending(ctx, s.team.Tenant, s.admin); err != nil || len(got) != 0 {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := s.svc.Answer(ctx, s.visitor(), made.ID, true); !isType(err, errx.TypeNotFound) {
		t.Fatalf("changed their mind: %v", err)
	}
}

func TestPausedLetsNobodyIn(t *testing.T) {
	ctx, s := t.Context(), invitingTeam(t)
	s.idp.Mail()
	link := s.link(t, 25)
	email := s.email(t, s.admin, team.InviteByEmail{Email: bobs})
	proposal := s.email(t, s.member, team.InviteByEmail{Email: "cat@acme.test"})
	s.door(t, team.Door{Policy: team.InviteApproval, Paused: true})
	for name, do := range map[string]func() error{
		"link":        func() error { _, err := s.svc.JoinByLink(ctx, s.visitor(), link.Token); return err },
		"see a link":  func() error { _, err := s.svc.PreviewLink(ctx, link.Token); return err },
		"sign up":     func() error { return s.svc.SignUpByLink(ctx, team.LinkSignup{Token: link.Token, Email: "d@acme.test"}) },
		"accept":      func() error { return s.svc.Accept(ctx, team.Acceptance{Token: email.Token}) },
		"answer":      func() error { _, err := s.svc.Answer(ctx, s.visitor(), email.ID, true); return err },
		"approve":     func() error { _, err := s.svc.Decide(ctx, s.team.Tenant, s.admin, proposal.ID, true); return err },
		"a channel's": func() error { _, err := s.svc.Invite(ctx, s.team.Tenant, "e@acme.test", false); return err },
		"again":       func() error { _, err := s.svc.Reissue(ctx, s.team.Tenant, email.ProviderID); return err },
		"another link": func() error {
			_, err := s.svc.InviteByLink(ctx, s.team.Tenant, s.owner, team.InviteByLink{})
			return err
		},
	} {
		if err := do(); !isType(err, errx.TypeBusiness) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// On the page of the identity provider nobody asks Ahoy.
	s.idp.AcceptAs(bobs, s.bob)
	if err := s.svc.Join(ctx, s.team.Tenant, s.bob, s.now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.Admit(ctx, s.team.Tenant, s.bob); !isType(err, errx.TypeNotFound) {
		t.Errorf("admitted: %v", err)
	}
	if _, err := s.svc.Enter(ctx, s.visitor(), s.team.Slug); err == nil {
		t.Error("entered")
	}
	if _, err := s.svc.Admit(ctx, s.team.Tenant, s.member); err != nil {
		t.Errorf("someone who was in: %v", err)
	}
	s.door(t, team.Door{Policy: team.InviteApproval})
	if _, err := s.svc.Enter(ctx, s.visitor(), s.team.Slug); err != nil {
		t.Errorf("afterwards: %v", err)
	}
}

func TestSettleCountsWhatWasAcceptedElsewhere(t *testing.T) {
	ctx, s := context.Background(), invitingTeam(t)
	made := s.email(t, s.admin, team.InviteByEmail{Email: bobs, Rooms: []identity.RoomID{identity.NewRoomID()}})
	if err := s.svc.Settle(ctx, s.team.Tenant, s.bob); err != nil || s.count(team.EventInvitationUsed) != 0 {
		t.Fatalf("nobody accepted: %v", err)
	}
	s.idp.AcceptAs(bobs, s.bob)
	s.now = made.ExpiresAt.Add(time.Hour) // they arrive late, having accepted in time
	for range 2 {
		if err := s.svc.Settle(ctx, s.team.Tenant, s.bob); err != nil {
			t.Fatal(err)
		}
	}
	if n := s.count(team.EventInvitationUsed); n != 1 {
		t.Fatalf("counted %d times", n)
	}
}

func TestAChannelDoesNotRevokeWhatTheTeamInvited(t *testing.T) {
	ctx, s := t.Context(), invitingTeam(t)
	made := s.email(t, s.admin, team.InviteByEmail{Email: bobs})
	if err := s.svc.Revoke(ctx, s.team.Tenant, made.ProviderID); err != nil || !s.idp.Pending(bobs) {
		t.Fatalf("%v", err)
	}
	if err := s.svc.Withdraw(ctx, s.team.Tenant, s.admin, made.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.svc.Revoke(ctx, s.team.Tenant, made.ProviderID); err != nil || s.idp.Pending(bobs) {
		t.Fatalf("%v", err)
	}
}

func TestOnlyAnAdministratorBringsBackWhoWasTakenOut(t *testing.T) {
	ctx, s := t.Context(), invitingTeam(t)
	s.door(t, team.Door{Policy: team.InviteEveryone})
	link := s.link(t, 25)
	early := s.email(t, s.member, team.InviteByEmail{Email: bobs}) // not used: he comes with the link
	if _, err := s.svc.JoinByLink(ctx, s.visitor(), link.Token); err != nil {
		t.Fatal(err)
	}
	s.now = s.now.Add(time.Minute)
	if err := s.svc.Expel(ctx, s.team.Tenant, s.admin, s.bob); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.Answer(ctx, s.visitor(), early.ID, true); !isType(err, errx.TypeNotFound) || s.idp.Pending(bobs) {
		t.Fatalf("an earlier invitation: %v, open %v", err, s.idp.Pending(bobs))
	}
	again := s.email(t, s.member, team.InviteByEmail{Email: bobs})
	if again.State != team.InvitationProposed || s.idp.Pending(bobs) {
		t.Fatalf("a member brings him back: %+v", again)
	}
	if _, err := s.svc.Decide(ctx, s.team.Tenant, s.admin, again.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.Answer(ctx, s.visitor(), again.ID, true); err != nil || !s.in(t, s.bob) {
		t.Fatalf("an administrator does: %v", err)
	}
}

func TestTakingSomeoneOutEndsWhatAChannelSent(t *testing.T) {
	ctx, s := t.Context(), invitingTeam(t)
	if _, err := s.svc.Invite(ctx, s.team.Tenant, bobs, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.JoinByLink(ctx, s.visitor(), s.link(t, 25).Token); err != nil {
		t.Fatal(err)
	}
	s.now = s.now.Add(time.Minute)
	if err := s.svc.Expel(ctx, s.team.Tenant, s.admin, s.bob); err != nil || s.idp.Pending(bobs) {
		t.Fatalf("%v, open %v", err, s.idp.Pending(bobs))
	}
}

func TestLinksEndWithTheRightToMakeThem(t *testing.T) {
	for name, tc := range map[string]struct {
		by     func(*inviting) identity.UserID
		change func(*testing.T, *inviting)
		works  bool
	}{
		"a member's, and members propose": {func(s *inviting) identity.UserID { return s.member }, func(t *testing.T, s *inviting) { s.door(t, team.Door{Policy: team.InviteApproval}) }, false},
		"an administrator's":              {func(s *inviting) identity.UserID { return s.admin }, func(t *testing.T, s *inviting) { s.door(t, team.Door{Policy: team.InviteAdmins}) }, true},
		"of who is a member now": {func(s *inviting) identity.UserID { return s.admin }, func(t *testing.T, s *inviting) {
			s.door(t, team.Door{Policy: team.InviteAdmins})
			if err := s.svc.ChangeRole(t.Context(), s.team.Tenant, s.owner, s.admin, team.ChangeRole{Role: permission.RoleMember}); err != nil {
				t.Fatal(err)
			}
		}, false},
		"of who is a member now, and members make them": {func(s *inviting) identity.UserID { return s.admin }, func(t *testing.T, s *inviting) {
			if err := s.svc.ChangeRole(t.Context(), s.team.Tenant, s.owner, s.admin, team.ChangeRole{Role: permission.RoleMember}); err != nil {
				t.Fatal(err)
			}
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			s := invitingTeam(t)
			s.door(t, team.Door{Policy: team.InviteEveryone})
			link, err := s.svc.InviteByLink(t.Context(), s.team.Tenant, tc.by(s), team.InviteByLink{})
			if err != nil {
				t.Fatal(err)
			}
			tc.change(t, s)
			if _, err := s.svc.JoinByLink(t.Context(), s.visitor(), link.Token); (err == nil) != tc.works {
				t.Fatalf("%v", err)
			}
		})
	}
}

func TestPausedKeepsOutTheAgentsOfWhoHasNotArrived(t *testing.T) {
	s := invitingTeam(t)
	s.email(t, s.admin, team.InviteByEmail{Email: bobs})
	s.idp.AcceptAs(bobs, s.bob) // on the page of the identity provider
	s.door(t, team.Door{Policy: team.InviteApproval, Paused: true})
	if s.in(t, s.bob) || !s.in(t, s.member) {
		t.Fatal("the pause is for whoever has not arrived, and nobody else")
	}
	s.door(t, team.Door{Policy: team.InviteApproval})
	if !s.in(t, s.bob) {
		t.Fatal("still out")
	}
}
