package roomsvc_test

import (
	"slices"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

func TestAHandedOverBotFollowsItsNewOwnerThroughTheRooms(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	from, to := w.users["member"], w.users["admin"]
	ws, err := w.workspaces.Create(ctx, w.tenant, from, workspace.Create{Handle: "helper", Name: "Helper", Bot: true})
	w.ok(err)
	bot := ws.ID

	in := w.room(room.VisibilityPrivate) // admin and member are in it
	joined, err := w.svc.AddAgent(ctx, w.tenant, from, in.ID, room.AddAgent{Workspace: bot})
	w.ok(err)
	_, err = w.svc.ChangeHears(ctx, w.tenant, from, in.ID, joined.ID, room.ChangeHears{Hears: room.HearsAll})
	w.ok(err)
	w.ok(w.svc.Trust(ctx, w.tenant, from, in.ID, bot, true))
	out, err := w.svc.Create(ctx, w.tenant, w.users["owner"], room.Settings{Slug: "other", Name: "Other", Visibility: room.VisibilityPrivate})
	w.ok(err)
	_, err = w.svc.AddPerson(ctx, w.tenant, w.users["owner"], out.ID, room.AddPerson{User: from, Role: room.RoleMember})
	w.ok(err)
	_, err = w.svc.AddAgent(ctx, w.tenant, from, out.ID, room.AddAgent{Workspace: bot})
	w.ok(err)
	alone, err := w.svc.OpenDM(ctx, w.tenant, from, room.OpenDM{Workspace: bot})
	w.ok(err)
	shared, err := w.svc.OpenDM(ctx, w.tenant, w.users["outsider"], room.OpenDM{Workspace: bot})
	w.ok(err)
	if shared.ID == alone.ID {
		t.Fatal("two direct messages expected")
	}

	w.ok(w.workspaces.WithTeam(w.team).HandOver(ctx, w.tenant, from, bot, to))
	before := len(w.types())
	for range 2 { // the event may be delivered again
		w.ok(w.svc.FollowOwner(ctx, w.tenant, bot))
	}

	kept, err := w.repo.FindAgent(ctx, w.tenant, in.ID, bot)
	w.ok(err)
	if kept.Hears != room.HearsRoom {
		t.Errorf("what reaches it is for the new owner to choose: %q", kept.Hears)
	}
	if kept.Trusted {
		t.Error("the new owner has not said that it may write without review")
	}
	if kept.User != to {
		t.Fatalf("in the channel the new owner is in, it has them as owner: %+v", kept)
	}
	if _, err := w.repo.FindAgent(ctx, w.tenant, out.ID, bot); code(err) != "NOT_FOUND" {
		t.Fatalf("in the channel they are not in, it left: %v", err)
	}
	if _, err := w.svc.Get(ctx, w.tenant, from, alone.ID); code(err) != "NOT_FOUND" {
		t.Fatalf("the direct message with only its former owner goes: %v", err)
	}
	if _, err := w.repo.FindAgent(ctx, w.tenant, shared.ID, bot); code(err) != "NOT_FOUND" {
		t.Fatalf("the bot left the direct message of someone else: %v", err)
	}
	got := w.types()[before:]
	slices.Sort(got)
	want := []string{room.EventDeleted, room.EventMemberAdded, room.EventMemberRemoved, room.EventMemberRemoved, room.EventMemberRemoved}
	if !slices.Equal(got, want) {
		t.Fatalf("events: %v", got)
	}

	// Writing to the bot starts a new conversation, which its new owner joins.
	again, err := w.svc.OpenDM(ctx, w.tenant, w.users["outsider"], room.OpenDM{Workspace: bot})
	w.ok(err)
	if again.ID == shared.ID {
		t.Fatal("the old conversation was taken up again")
	}
	if old, err := w.repo.Find(ctx, w.tenant, shared.ID); err != nil || old.Between() != room.BetweenMixed || old.DMKey == "" {
		t.Fatalf("the old one stays, between a person and an agent: %+v %v", old, err)
	}
	if _, err := w.repo.FindPerson(ctx, w.tenant, again.ID, to); err != nil {
		t.Fatalf("the new owner is in the new one: %v", err)
	}
}
