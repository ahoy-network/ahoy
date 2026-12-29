package roomsvc_test

import (
	"slices"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

func (w *world) inside(id identity.RoomID, handle string) bool {
	w.t.Helper()
	_, err := w.repo.FindPerson(ctx, w.tenant, id, w.users[handle])
	return err == nil
}

func (w *world) add(slug string, v room.Visibility, j room.JoinPolicy) identity.RoomID {
	w.t.Helper()
	view, err := w.svc.Create(ctx, w.tenant, w.users["owner"], room.Settings{Slug: slug, Name: slug, Visibility: v, JoinPolicy: j})
	w.ok(err)
	return view.ID
}

func TestANewTeamStartsWithAChannel(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	for range 2 {
		w.ok(w.svc.Found(ctx, w.tenant, w.users["owner"]))
	}
	rooms, err := w.repo.Defaults(ctx, w.tenant)
	w.ok(err)
	if len(rooms) != 1 || rooms[0].Slug != "general" || rooms[0].JoinPolicy != room.JoinOpen {
		t.Fatalf("%+v", rooms)
	}
	if m := w.member(rooms[0].ID, "owner"); m.Role != room.RoleOwner {
		t.Fatalf("%+v", m)
	}
}

func TestWelcome(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	start, other := w.add("start", room.VisibilityTeam, room.JoinInvite), w.add("other", room.VisibilityTeam, room.JoinOpen)
	hidden := w.add("hidden", room.VisibilityPrivate, room.JoinInvite)
	boss := w.users["outsider"] // an administrator of the team, in none of them
	if got := code(w.svc.SetDefault(ctx, w.tenant, boss, hidden, true)); got != "NOT_FOUND" {
		t.Fatalf("a private channel: %s", got)
	}
	for range 2 {
		w.ok(w.svc.SetDefault(ctx, w.tenant, boss, start, true))
	}
	for range 2 {
		w.ok(w.svc.Welcome(ctx, w.tenant, w.users["newcomer"]))
	}
	if !w.inside(start, "newcomer") || w.inside(other, "newcomer") || w.inside(hidden, "newcomer") {
		t.Fatal("in the wrong channels")
	}
	added := slices.DeleteFunc(w.types(), func(typ string) bool { return typ != room.EventMemberAdded })
	if len(added) != 1 {
		t.Fatalf("%d arrivals", len(added))
	}

	// One that becomes private is not for everyone any more.
	private, invite := room.VisibilityPrivate, room.JoinInvite
	_, err := w.svc.Update(ctx, w.tenant, w.users["owner"], start, room.Update{Visibility: &private, JoinPolicy: &invite})
	w.ok(err)
	w.ok(w.svc.Welcome(ctx, w.tenant, w.users["target"]))
	if w.inside(start, "target") {
		t.Fatal("a private channel let someone in")
	}
}

func TestAnInvitationOpensOnlyWhatItsAuthorCould(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	open, closed := w.add("open", room.VisibilityTeam, room.JoinOpen), w.add("closed", room.VisibilityTeam, room.JoinInvite)
	private := w.add("private", room.VisibilityPrivate, room.JoinInvite)
	_, err := w.svc.AddPerson(ctx, w.tenant, w.users["owner"], private, room.AddPerson{User: w.users["member"], Role: room.RoleMember})
	w.ok(err)
	all := []identity.RoomID{open, closed, private, identity.NewRoomID()}
	w.ok(w.svc.Bring(ctx, w.tenant, w.users["member"], w.users["newcomer"], all))
	if !w.inside(open, "newcomer") || w.inside(closed, "newcomer") || w.inside(private, "newcomer") {
		t.Fatal("someone who manages none of them")
	}
	for range 2 {
		w.ok(w.svc.Bring(ctx, w.tenant, w.users["owner"], w.users["newcomer"], all))
	}
	if !w.inside(closed, "newcomer") || !w.inside(private, "newcomer") {
		t.Fatal("whoever manages them")
	}
	if m := w.member(private, "newcomer"); m.Role != room.RoleMember || m.AddedBy != w.users["owner"] {
		t.Fatalf("%+v", m)
	}
}
