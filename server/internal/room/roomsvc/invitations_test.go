package roomsvc_test

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/team"
)

const invitee = "new@acme.test"

func (w *world) want(code_ string, err error) {
	w.t.Helper()
	if code(err) != code_ {
		w.t.Fatalf("want %q, got %v", code_, err)
	}
}

func (w *world) link(id identity.RoomID, input room.InviteByLink) room.IssuedInvitation {
	w.t.Helper()
	i, err := w.svc.InviteByLink(ctx, w.tenant, w.users["admin"], id, input)
	w.ok(err)
	return i
}

func (w *world) email(id identity.RoomID) room.IssuedInvitation {
	w.t.Helper()
	i, err := w.svc.InviteByEmail(ctx, w.tenant, w.users["admin"], id, room.InviteByEmail{Email: " New@Acme.test ", Role: room.RoleObserver})
	w.ok(err)
	return i
}

func (w *world) redeem(user, token string) error {
	_, err := w.svc.Redeem(ctx, w.tenant, w.users[user], token)
	return err
}

func (w *world) open(id identity.RoomID) []room.InvitationView {
	w.t.Helper()
	res, err := w.svc.Invitations(ctx, w.tenant, w.users["owner"], id, query.Pagination{})
	w.ok(err)
	return res.Items
}

func TestInvitationsAreForWhoManagesTheRoom(t *testing.T) {
	for role, want := range map[string]string{"owner": "", "admin": "", "member": "FORBIDDEN", "observer": "FORBIDDEN", "outsider": "NOT_FOUND"} {
		t.Run(role, func(t *testing.T) {
			w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
			id := w.room(room.VisibilityPrivate).ID
			made := w.link(id, room.InviteByLink{})
			me := w.users[role]
			_, err := w.svc.InviteByLink(ctx, w.tenant, me, id, room.InviteByLink{})
			w.want(want, err)
			_, err = w.svc.InviteByEmail(ctx, w.tenant, me, id, room.InviteByEmail{Email: invitee})
			w.want(want, err)
			if pending := w.team.Pending(invitee); pending != (want == "") {
				t.Errorf("invited to the team: %v", pending)
			}
			_, err = w.svc.Invitations(ctx, w.tenant, me, id, query.Pagination{})
			w.want(want, err)
			w.want(want, w.svc.RevokeInvitation(ctx, w.tenant, me, id, made.ID))
		})
	}
}

func TestInvitationInput(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	id := w.room(room.VisibilityTeam).ID
	for _, in := range []room.InviteByLink{{Role: room.RoleOwner}, {Role: "boss"}, {Days: 31}, {Days: -1}, {MaxUses: -1}, {MaxUses: 1001}} {
		_, err := w.svc.InviteByLink(ctx, w.tenant, w.users["owner"], id, in)
		w.want("VALIDATION", err)
	}
	for _, in := range []room.InviteByEmail{{}, {Email: "nobody"}, {Email: "Bob <bob@acme.test>"}, {Email: invitee, Role: room.RoleOwner}} {
		_, err := w.svc.InviteByEmail(ctx, w.tenant, w.users["owner"], id, in)
		w.want("VALIDATION", err)
	}
}

func TestLink(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	id := w.room(room.VisibilityPrivate).ID
	made := w.link(id, room.InviteByLink{Role: room.RoleObserver, MaxUses: 1})
	if made.Token == "" || made.Inviter.Handle != "admin" || !made.ExpiresAt.Equal(at.Add(7*24*time.Hour)) {
		t.Fatalf("made: %+v", made)
	}

	// Who is inside neither spends a use nor changes role.
	w.ok(w.redeem("member", made.Token))
	if m := w.member(id, "member"); m.Role != room.RoleMember || w.open(id)[0].Uses != 0 {
		t.Fatalf("a member used it up: %+v", m)
	}

	view, err := w.svc.Redeem(ctx, w.tenant, w.users["newcomer"], made.Token)
	w.ok(err)
	if view.ID != id || w.member(id, "newcomer").Role != room.RoleObserver {
		t.Fatalf("entered: %+v", view)
	}
	if got := w.types(); !slices.Equal(got[len(got)-2:], []string{room.EventInvitationUsed, room.EventMemberAdded}) {
		t.Fatalf("events: %v", got)
	}
	w.ok(w.redeem("newcomer", made.Token)) // again: already in
	if len(w.open(id)) != 0 {
		t.Fatal("a used up link is still open")
	}
}

// TestInvalidInvitations: every token that does not work gets the same answer.
func TestInvalidInvitations(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	id := w.room(room.VisibilityPrivate).ID
	usedUp := w.link(id, room.InviteByLink{MaxUses: 1})
	w.ok(w.redeem("newcomer", usedUp.Token))
	revoked := w.link(id, room.InviteByLink{})
	w.ok(w.svc.RevokeInvitation(ctx, w.tenant, w.users["owner"], id, revoked.ID))
	expired := w.link(id, room.InviteByLink{Days: 1})

	answer := team.ErrInvalidInvitation().Error()
	for name, token := range map[string]string{"empty": "", "unknown": "x", "used up": usedUp.Token, "revoked": revoked.Token} {
		if err := w.redeem("outsider", token); err == nil || err.Error() != answer {
			t.Errorf("%s: %v", name, err)
		}
	}
	valid := w.link(id, room.InviteByLink{})
	if _, err := w.svc.Redeem(ctx, identity.NewTenantID(), w.users["outsider"], valid.Token); err == nil || err.Error() != answer {
		t.Errorf("another tenant: %v", err)
	}
	w.svc.WithClock(func() time.Time { return at.Add(24 * time.Hour) })
	if err := w.redeem("outsider", expired.Token); err == nil || err.Error() != answer {
		t.Errorf("expired: %v", err)
	}
}

func TestRevokeInvitation(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	id := w.room(room.VisibilityTeam).ID
	made := w.link(id, room.InviteByLink{})
	second, err := w.svc.Create(ctx, w.tenant, w.users["outsider"], room.Settings{Slug: "second", Name: "Second"})
	w.ok(err)
	w.want("NOT_FOUND", w.svc.RevokeInvitation(ctx, w.tenant, w.users["outsider"], second.ID, made.ID))
	w.ok(w.svc.RevokeInvitation(ctx, w.tenant, w.users["owner"], id, made.ID))
	before := len(w.types())
	w.ok(w.svc.RevokeInvitation(ctx, w.tenant, w.users["owner"], id, made.ID))
	if len(w.types()) != before || len(w.open(id)) != 0 {
		t.Fatal("revoking twice should do nothing")
	}
}

func TestEmailInvitation(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	id := w.room(room.VisibilityPrivate).ID
	made := w.email(id)
	if made.Email != invitee || made.Token == "" || made.Delivery != team.DeliverySkipped || !made.Issued {
		t.Fatalf("made: %+v", made)
	}
	_, err := w.svc.InviteByEmail(ctx, w.tenant, w.users["owner"], id, room.InviteByEmail{Email: invitee})
	w.want("CONFLICT", err)

	w.want("NOT_FOUND", w.redeem("newcomer", made.Token)) // not accepted yet
	w.team.AcceptAs(invitee, w.users["newcomer"])
	w.want("NOT_FOUND", w.redeem("outsider", made.Token)) // someone else's
	w.ok(w.svc.RedeemAccepted(ctx, w.tenant, w.users["outsider"], invitee))
	if _, err := w.repo.FindPerson(ctx, w.tenant, id, w.users["outsider"]); err == nil {
		t.Fatal("the same email is not enough to enter")
	}

	w.ok(w.redeem("newcomer", made.Token))
	if w.member(id, "newcomer").Role != room.RoleObserver {
		t.Fatal("wrong role")
	}
	w.ok(w.svc.RemoveMember(ctx, w.tenant, w.users["owner"], id, w.member(id, "newcomer").ID))
	w.ok(w.svc.RedeemAccepted(ctx, w.tenant, w.users["newcomer"], invitee))
	if _, err := w.repo.FindPerson(ctx, w.tenant, id, w.users["newcomer"]); err == nil {
		t.Fatal("signing in brought back someone who was removed")
	}
	_, err = w.svc.InviteByEmail(ctx, w.tenant, w.users["owner"], id, room.InviteByEmail{Email: invitee})
	w.want("CONFLICT", err) // in the team already
}

// TestSigningInRedeems covers whoever accepts on the identity provider's page,
// invited by two rooms with one invitation to the team.
func TestSigningInRedeems(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	first := w.room(room.VisibilityPrivate).ID
	w.email(first)
	other, err := w.svc.Create(ctx, w.tenant, w.users["admin"], room.Settings{Slug: "second", Name: "Second", Visibility: room.VisibilityPrivate})
	w.ok(err)
	again := w.email(other.ID)
	if again.Token != "" || again.Delivery != team.DeliveryPending || !again.Issued {
		t.Fatalf("second: %+v", again)
	}
	w.team.AcceptAs(invitee, w.users["newcomer"])
	w.svc.WithClock(func() time.Time { return at.Add(60 * 24 * time.Hour) }) // accepted in time, signed in late

	down := errors.New("down")
	w.team.Fail(down)
	if err := w.svc.RedeemAccepted(ctx, w.tenant, w.users["newcomer"], invitee); !errors.Is(err, down) {
		t.Fatalf("an unknown answer must be tried again: %v", err)
	}
	w.team.Fail(nil)
	for range 2 {
		w.ok(w.svc.RedeemAccepted(ctx, w.tenant, w.users["newcomer"], "New@acme.test"))
	}
	w.member(first, "newcomer")
	w.member(other.ID, "newcomer")
}

func TestRevokeAcceptedInvitationAfterItExpires(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	id := w.room(room.VisibilityPrivate).ID
	w.email(id)
	w.team.AcceptAs(invitee, w.users["newcomer"])
	w.svc.WithClock(func() time.Time { return at.Add(60 * 24 * time.Hour) })

	open := w.open(id)
	if len(open) != 1 {
		t.Fatalf("it still lets someone in, so it must be listed: %+v", open)
	}
	w.ok(w.svc.RevokeInvitation(ctx, w.tenant, w.users["owner"], id, open[0].ID))
	w.ok(w.svc.RedeemAccepted(ctx, w.tenant, w.users["newcomer"], invitee))
	if _, err := w.repo.FindPerson(ctx, w.tenant, id, w.users["newcomer"]); err == nil {
		t.Fatal("entered with a revoked invitation")
	}
}

func TestWithdrawFromTeam(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	first := w.room(room.VisibilityPrivate).ID
	a := w.email(first)
	other, err := w.svc.Create(ctx, w.tenant, w.users["admin"], room.Settings{Slug: "second", Name: "Second"})
	w.ok(err)
	w.email(other.ID)

	w.ok(w.svc.RevokeInvitation(ctx, w.tenant, w.users["owner"], first, a.ID))
	w.ok(w.svc.WithdrawFromTeam(ctx, w.tenant, []string{a.TeamInvitation}))
	if !w.team.Pending(invitee) {
		t.Fatal("the other room still waits for them")
	}
	w.ok(w.svc.Delete(ctx, w.tenant, w.users["admin"], other.ID))
	events := w.events.Events()
	var deleted room.Deleted
	if err := json.Unmarshal(events[len(events)-1].Payload, &deleted); err != nil || !slices.Equal(deleted.TeamInvitations, []string{a.TeamInvitation}) {
		t.Fatalf("deleted: %+v", events[len(events)-1])
	}
	w.ok(w.svc.WithdrawFromTeam(ctx, w.tenant, deleted.TeamInvitations))
	if w.team.Pending(invitee) {
		t.Fatal("nobody waits for them any more")
	}
}

func TestRenewInvitation(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	id := w.room(room.VisibilityPrivate).ID
	made, link := w.email(id), w.link(id, room.InviteByLink{})
	renew := func(user string, room identity.RoomID, inv identity.InvitationID) (string, error) {
		again, err := w.svc.RenewInvitation(ctx, w.tenant, w.users[user], room, inv)
		return again.Token, err
	}
	for user, want := range map[string]string{"member": "FORBIDDEN", "outsider": "NOT_FOUND"} {
		_, err := renew(user, id, made.ID)
		w.want(want, err)
	}
	second, err := w.svc.Create(ctx, w.tenant, w.users["outsider"], room.Settings{Slug: "second", Name: "Second"})
	w.ok(err)
	_, err = renew("outsider", second.ID, made.ID)
	w.want("NOT_FOUND", err)
	_, err = renew("owner", id, link.ID)
	w.want("CONFLICT", err)

	token, err := renew("owner", id, made.ID)
	w.ok(err)
	if token == "" || token == made.Token || len(w.open(id)) != 2 {
		t.Fatalf("renewed: %q, open %+v", token, w.open(id))
	}
	w.team.AcceptAs(invitee, w.users["newcomer"])
	w.want("NOT_FOUND", w.redeem("newcomer", made.Token))
	w.ok(w.redeem("newcomer", token))
	if w.member(id, "newcomer").Role != room.RoleObserver {
		t.Fatal("wrong role")
	}
	_, err = renew("owner", id, made.ID)
	w.want("CONFLICT", err)
}

func TestFailedEmailInvitationLeavesNothing(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	id := w.room(room.VisibilityTeam).ID
	w.team.Fail(errx.External("iamkit is down"))
	_, err := w.svc.InviteByEmail(ctx, w.tenant, w.users["owner"], id, room.InviteByEmail{Email: invitee})
	w.want("EXTERNAL", err)
	if len(w.open(id)) != 0 {
		t.Fatal("an invitation was stored")
	}
}

func TestOwnerless(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	id := w.room(room.VisibilityPrivate).ID
	bot := w.agent("owner")
	_, err := w.svc.AddAgent(ctx, w.tenant, w.users["owner"], id, room.AddAgent{Workspace: bot, Role: room.RoleMember})
	w.ok(err)
	boss, target := w.users["outsider"], w.member(id, "target").ID // boss is not in the room

	list, err := w.svc.Ownerless(ctx, w.tenant, boss)
	if err != nil || len(list) != 0 {
		t.Fatalf("with its owner in the team: %+v %v", list, err)
	}
	w.want("NOT_FOUND", w.svc.TransferOwnerless(ctx, w.tenant, boss, id, target))
	w.want("NOT_FOUND", w.svc.DeleteOwnerless(ctx, w.tenant, boss, id))

	w.team.Remove(w.users["owner"])
	w.team.Remove(w.users["member"])
	list, err = w.svc.Ownerless(ctx, w.tenant, boss)
	w.ok(err)
	if len(list) != 1 || list[0].ID != id || list[0].Owner.Handle != "owner" || len(list[0].People) != 3 {
		t.Fatalf("ownerless: %+v", list)
	}

	w.team.Fail(errx.External("iamkit is down"))
	w.want("EXTERNAL", w.svc.DeleteOwnerless(ctx, w.tenant, boss, id))
	w.team.Fail(nil)
	w.want("FORBIDDEN", w.svc.DeleteOwnerless(ctx, w.tenant, w.users["member"], id)) // an administrator who left
	w.want("VALIDATION", w.svc.TransferOwnerless(ctx, w.tenant, boss, id, w.member(id, "member").ID))

	w.ok(w.svc.TransferOwnerless(ctx, w.tenant, boss, id, target))
	if w.member(id, "target").Role != room.RoleOwner {
		t.Fatal("not transferred")
	}
	if _, err := w.repo.FindPerson(ctx, w.tenant, id, w.users["owner"]); err == nil {
		t.Fatal("the previous owner is still in")
	}
	if _, err := w.repo.FindAgent(ctx, w.tenant, id, bot); err == nil {
		t.Fatal("the agent of the previous owner is still in")
	}
	for _, e := range w.events.Events() {
		if e.Type == room.EventTransferred && e.Actor.User != boss {
			t.Fatalf("the audit log must name the administrator: %+v", e)
		}
	}
	if _, err := w.svc.Get(ctx, w.tenant, boss, id); code(err) != "NOT_FOUND" {
		t.Fatalf("the administrator can read the room: %v", err)
	}

	w.team.Remove(w.users["target"])
	w.ok(w.svc.DeleteOwnerless(ctx, w.tenant, boss, id))
	if _, err := w.repo.Find(ctx, w.tenant, id); err == nil {
		t.Fatal("not deleted")
	}
}
