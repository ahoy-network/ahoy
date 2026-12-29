package roomsvc_test

import (
	"slices"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

// hosting is a team where outsider is a guest, in one room of two.
func hosting(t *testing.T) (w *world, in, open identity.RoomID) {
	t.Helper()
	w = newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	w.team.Give(w.users["outsider"], permission.RoleGuest)
	in, open = w.add("theirs", room.VisibilityTeam, room.JoinInvite), w.add("open", room.VisibilityTeam, room.JoinOpen)
	_, err := w.svc.AddPerson(ctx, w.tenant, w.users["owner"], in, room.AddPerson{User: w.users["outsider"]})
	w.ok(err)
	return w, in, open
}

func TestAGuestOnlySeesTheirRooms(t *testing.T) {
	w, in, open := hosting(t)
	guest := w.users["outsider"]
	if v, err := w.svc.Get(ctx, w.tenant, guest, in); err != nil || v.Role != room.RoleMember || v.Guests != 1 || v.People != 2 {
		t.Fatalf("%+v %v", v, err)
	}
	for name, try := range map[string]func() error{
		"get":     func() error { _, err := w.svc.Get(ctx, w.tenant, guest, open); return err },
		"join":    func() error { _, err := w.svc.Join(ctx, w.tenant, guest, open); return err },
		"leave":   func() error { return w.svc.Leave(ctx, w.tenant, guest, open) },
		"members": func() error { _, err := w.svc.Members(ctx, w.tenant, guest, open, query.Pagination{}); return err },
		"access":  func() error { _, err := w.svc.Access(ctx, w.tenant, room.Participant{User: guest}, open); return err },
		"delete":  func() error { return w.svc.Delete(ctx, w.tenant, guest, open) },
		"invitations": func() error {
			_, err := w.svc.Invitations(ctx, w.tenant, guest, open, query.Pagination{})
			return err
		},
	} {
		if got := code(try()); got != "NOT_FOUND" {
			t.Errorf("%s: %s", name, got)
		}
	}
	joined := false
	for name, tc := range map[string]struct {
		filter room.Filter
		want   int
	}{
		"all": {room.Filter{Kind: room.KindRoom}, 1}, "to join": {room.Filter{Kind: room.KindRoom, Joined: &joined}, 0},
	} {
		page, err := w.svc.List(ctx, w.tenant, guest, tc.filter, query.Pagination{})
		if err != nil || page.Page.Total != tc.want || len(page.Items) != tc.want || page.Items == nil {
			t.Errorf("%s: %+v %v", name, page, err)
		}
	}
}

func TestAGuestRunsNothing(t *testing.T) {
	w, in, _ := hosting(t)
	owner, guest := w.users["owner"], w.users["outsider"]
	_, err := w.svc.Create(ctx, w.tenant, guest, room.Settings{Slug: "mine", Name: "Mine"})
	w.want("FORBIDDEN", err)
	me := w.member(in, "outsider")
	_, err = w.svc.ChangeRole(ctx, w.tenant, owner, in, me.ID, room.ChangeRole{Role: room.RoleAdmin})
	w.want("BUSINESS", err)
	_, err = w.svc.Transfer(ctx, w.tenant, owner, in, me.ID)
	w.want("BUSINESS", err)
	_, err = w.svc.ChangeRole(ctx, w.tenant, owner, in, me.ID, room.ChangeRole{Role: room.RoleObserver})
	w.ok(err)
	other := w.add("other", room.VisibilityTeam, room.JoinInvite)
	_, err = w.svc.AddPerson(ctx, w.tenant, owner, other, room.AddPerson{User: guest, Role: room.RoleAdmin})
	w.want("BUSINESS", err)
}

func TestWhoeverBecomesAGuestStopsManaging(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	owned, managed := w.add("owned", room.VisibilityTeam, room.JoinInvite), w.add("managed", room.VisibilityTeam, room.JoinInvite)
	_, err := w.svc.AddPerson(ctx, w.tenant, w.users["owner"], owned, room.AddPerson{User: w.users["member"]})
	w.ok(err)
	_, err = w.svc.Transfer(ctx, w.tenant, w.users["owner"], owned, w.member(owned, "member").ID)
	w.ok(err)
	_, err = w.svc.AddPerson(ctx, w.tenant, w.users["owner"], managed, room.AddPerson{User: w.users["member"], Role: room.RoleAdmin})
	w.ok(err)
	w.team.Give(w.users["member"], permission.RoleGuest)

	for _, id := range []identity.RoomID{owned, managed} {
		name := "New"
		_, err := w.svc.Update(ctx, w.tenant, w.users["member"], id, room.Update{Name: &name})
		w.want("FORBIDDEN", err)
		if v, err := w.svc.Get(ctx, w.tenant, w.users["member"], id); err != nil || v.Role != room.RoleMember {
			t.Fatalf("%+v %v", v, err)
		}
		a, err := w.svc.Access(ctx, w.tenant, room.Participant{User: w.users["member"]}, id)
		if err != nil || a.Can(room.ActionManage) || !a.Can(room.ActionPost) {
			t.Fatalf("%+v %v", a, err)
		}
	}
	// What they own has no owner any more, and they stay in it.
	boss := w.users["outsider"]
	lost, err := w.svc.Ownerless(ctx, w.tenant, boss)
	if err != nil || len(lost) != 1 || lost[0].ID != owned || len(lost[0].People) != 1 || lost[0].People[0].User != w.users["owner"] {
		t.Fatalf("%+v %v", lost, err)
	}
	w.ok(w.svc.TransferOwnerless(ctx, w.tenant, boss, owned, w.member(owned, "owner").ID))
	if w.member(owned, "owner").Role != room.RoleOwner || w.member(owned, "member").Role != room.RoleMember {
		t.Fatal("wrong roles")
	}
}

func TestTheCircleOfAGuest(t *testing.T) {
	w, in, _ := hosting(t)
	owner, guest := w.users["owner"], w.users["outsider"]
	near, far, theirs := w.workspace("owner", workspace.VisibilityTeam), w.workspace("owner", workspace.VisibilityTeam), w.workspace("outsider", workspace.VisibilityTeam)
	_, err := w.svc.AddAgent(ctx, w.tenant, owner, in, room.AddAgent{Workspace: near})
	w.ok(err)
	of := func(u identity.UserID) identity.Circle {
		t.Helper()
		c, err := w.svc.Circle(ctx, w.tenant, u)
		w.ok(err)
		return c
	}
	c := of(guest)
	if c.Everyone || !c.HasPerson(owner) || !c.HasPerson(guest) || c.HasPerson(w.users["target"]) || !c.HasAgent(near, owner) || c.HasAgent(far, owner) {
		t.Fatalf("%+v", c)
	}
	if c := of(w.users["target"]); !c.Everyone || !c.IsGuest(guest) || !c.HasPerson(guest) || c.HasAgent(theirs, guest) || !c.HasAgent(far, owner) {
		t.Fatalf("a member: %+v", c)
	}
	_, err = w.svc.AddAgent(ctx, w.tenant, guest, in, room.AddAgent{Workspace: theirs})
	w.ok(err)
	if c := of(owner); !c.HasAgent(theirs, guest) {
		t.Fatalf("whoever shares the room finds it: %+v", c)
	}

	_, err = w.svc.OpenDM(ctx, w.tenant, guest, room.OpenDM{User: owner})
	w.ok(err)
	_, err = w.svc.OpenDM(ctx, w.tenant, guest, room.OpenDM{Workspace: near})
	w.ok(err)
	for name, to := range map[string]room.OpenDM{"a stranger": {User: w.users["target"]}, "an agent of the team": {Workspace: far}} {
		_, err = w.svc.OpenDM(ctx, w.tenant, guest, to)
		if code(err) != "NOT_FOUND" {
			t.Errorf("%s: %v", name, err)
		}
		_, err = w.svc.OpenDMAsAgent(ctx, w.tenant, room.Participant{User: guest, Workspace: theirs}, to)
		if code(err) != "NOT_FOUND" {
			t.Errorf("%s, by their agent: %v", name, err)
		}
	}
	_, err = w.svc.OpenDM(ctx, w.tenant, w.users["target"], room.OpenDM{Workspace: theirs})
	w.want("NOT_FOUND", err)
}

func TestAGuestIsNotUsheredAnywhere(t *testing.T) {
	w, _, open := hosting(t)
	w.ok(w.svc.SetDefault(ctx, w.tenant, w.users["owner"], open, true))
	w.ok(w.svc.Welcome(ctx, w.tenant, w.users["outsider"]))
	if w.inside(open, "outsider") {
		t.Fatal("a guest starts only where they were invited")
	}
	made, err := w.svc.InviteByLink(ctx, w.tenant, w.users["owner"], open, room.InviteByLink{})
	w.ok(err)
	_, err = w.svc.Redeem(ctx, w.tenant, w.users["outsider"], made.Token)
	w.want("FORBIDDEN", err)
}

func TestInvitingAGuest(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	id := w.room(room.VisibilityPrivate).ID
	owner, newcomer := w.users["owner"], w.users["newcomer"]
	_, err := w.svc.InviteByEmail(ctx, w.tenant, owner, id, room.InviteByEmail{Email: invitee, Role: room.RoleAdmin, Guest: true})
	w.want("VALIDATION", err)
	made, err := w.svc.InviteByEmail(ctx, w.tenant, owner, id, room.InviteByEmail{Email: invitee, Guest: true})
	w.ok(err)
	if open := w.open(id); len(open) != 1 || !open[0].Guest || !made.Guest {
		t.Fatalf("%+v", open)
	}
	w.team.Remove(newcomer)
	w.team.AcceptAs(invitee, newcomer)
	w.team.Give(newcomer, permission.RoleGuest)
	w.ok(w.svc.RedeemAccepted(ctx, w.tenant, newcomer, invitee))
	members, err := w.svc.Members(ctx, w.tenant, owner, id, query.Pagination{})
	w.ok(err)
	i := slices.IndexFunc(members.Items, func(p room.Profile) bool { return p.User == newcomer })
	if i < 0 || !members.Items[i].Guest {
		t.Fatalf("%+v", members.Items)
	}
}

func TestWhoeverHasNoRoomLeft(t *testing.T) {
	w, in, _ := hosting(t)
	guest := w.users["outsider"]
	_, err := w.svc.OpenDM(ctx, w.tenant, guest, room.OpenDM{User: w.users["owner"]})
	w.ok(err)
	roomless := func() bool {
		t.Helper()
		out, err := w.svc.Roomless(ctx, w.tenant, guest)
		w.ok(err)
		return out
	}
	if roomless() {
		t.Fatal("they are in one")
	}
	w.ok(w.svc.Leave(ctx, w.tenant, guest, in))
	if !roomless() {
		t.Fatal("a direct message does not count")
	}
}
