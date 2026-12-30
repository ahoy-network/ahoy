package noticesvc_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

func (w *world) channel(owner identity.UserID, slug string, v room.Visibility) identity.RoomID {
	w.t.Helper()
	r, err := w.rooms.Create(ctx, w.tenant, owner, room.Settings{Slug: slug, Name: slug, Visibility: v})
	w.ok(err)
	return r.ID
}

func (w *world) everywhere(admin identity.UserID) map[string]notice.Placed {
	w.t.Helper()
	page, err := w.svc.Everywhere(ctx, w.tenant, admin, query.Pagination{})
	w.ok(err)
	out := map[string]notice.Placed{}
	for _, x := range page.Items {
		out[x.Name] = x
	}
	return out
}

func TestAnAdministratorSeesEveryConnectorAndNoPrivateChannel(t *testing.T) {
	w := newWorld(t)
	w.app("WhatsApp")
	open, secret := w.channel(w.ann, "open", room.VisibilityTeam), w.channel(w.ann, "secret", room.VisibilityPrivate)
	for name, in := range map[string]identity.RoomID{"Sentry": open, "Grafana": secret} {
		_, err := w.svc.Create(ctx, w.tenant, w.ann, in, notice.Create{Name: name})
		w.ok(err)
	}
	got := w.everywhere(w.bob)
	if x := got["WhatsApp"]; len(got) != 3 || x.Place == nil || x.Place.ID != w.room || x.Manages {
		t.Fatalf("got %+v", got)
	}
	if x := got["Sentry"]; x.Place == nil || x.Place.Slug != "open" || x.Manages {
		t.Fatalf("a channel anyone finds: %+v", x)
	}
	if x := got["Grafana"]; x.Place != nil || x.Manages || x.By.Handle != "ann" {
		t.Fatalf("a private channel: %+v", x)
	}
	if x := w.everywhere(w.ann)["Grafana"]; x.Place == nil || !x.Manages {
		t.Fatalf("got %+v", x)
	}

	mine := w.channel(w.bob, "mine", room.VisibilityPrivate)
	if err := w.svc.MoveTo(ctx, w.tenant, w.bob, got["Grafana"].ID, mine); code(err) != "FORBIDDEN" {
		t.Fatalf("what comes for a private channel is not taken out of it: %v", err)
	}
	w.ok(w.svc.TakeOut(ctx, w.tenant, w.bob, got["Grafana"].ID))
	if got := w.everywhere(w.ann); len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
}

func TestAConnectorMovesToAnotherChannel(t *testing.T) {
	w := newWorld(t)
	app := w.app("WhatsApp")
	bot := w.agent(w.ann, "robot")
	w.link(app, bot, notice.Grants{})
	w.pair(app, notice.Pair{State: notice.PairingDone, Account: "+51 999"})
	ana := w.say(app, notice.Incoming{ID: "1", Thread: "519", From: "Ana", FromID: "519", Text: "hi"})
	waiting := w.write(w.bob, ana.ID, "hi Ana", true)
	sales, theirs := w.channel(w.ann, "sales", room.VisibilityPrivate), w.channel(w.bob, "theirs", room.VisibilityTeam)

	if err := w.svc.MoveTo(ctx, w.tenant, w.ann, app.ID, theirs); code(err) != "FORBIDDEN" {
		t.Fatalf("only to a channel that they manage: %v", err)
	}
	if err := w.svc.MoveTo(ctx, identity.NewTenantID(), w.ann, app.ID, sales); code(err) != "NOT_FOUND" {
		t.Fatalf("another server: %v", err)
	}
	w.events.Reset()
	w.ok(w.svc.MoveTo(ctx, w.tenant, w.ann, app.ID, sales))
	w.ok(w.svc.MoveTo(ctx, w.tenant, w.ann, app.ID, sales))
	if got := w.events.Types(); len(got) != 1 || got[0] != notice.EventSourceMoved {
		t.Fatalf("got %v", got)
	}
	x := w.everywhere(w.ann)["WhatsApp"]
	if x.Place == nil || x.Place.ID != sales || len(x.Agents) != 0 || x.Pairing.Account != "+51 999" || x.Waiting != 0 {
		t.Fatalf("got %+v", x)
	}
	if v := w.get(waiting.ID); v.Delivery != message.DeliveryFailed {
		t.Fatalf("what it had not sent: %+v", v)
	}
	if v := w.write(w.bob, ana.ID, "are you there?", true); w.get(v.ID).Delivery != message.DeliveryFailed {
		t.Fatal("nothing goes out from where it was")
	}

	in := notice.Incoming{ID: "2", Thread: "519", From: "Ana", FromID: "519", Text: "hello?"}
	if _, err := w.svc.Say(ctx, app, in); code(err) != "NOBODY_IN_CHARGE" {
		t.Fatalf("a request from before it moved is tried again: %v", err)
	}
	id, err := w.svc.Say(ctx, x.Source, in)
	w.ok(err)
	v, err := w.messages.Get(ctx, w.tenant, room.Participant{User: w.ann}, sales, id)
	w.ok(err)
	if !v.Thread.IsZero() || v.Outsider != "Ana" {
		t.Fatalf("it begins another thread there: %+v", v)
	}
}

func TestOnlyAnAdministratorTakesOutWhatTalksWithPeople(t *testing.T) {
	w := newWorld(t)
	app, hook := w.app("WhatsApp"), w.source("Sentry")
	if err := w.svc.Remove(ctx, w.tenant, w.ann, w.room, app.ID); code(err) != "FORBIDDEN" {
		t.Fatalf("got %v", err)
	}
	other := w.channel(w.ann, "other", room.VisibilityTeam)
	if err := w.svc.Remove(ctx, w.tenant, w.ann, other, app.ID); code(err) != "NOT_FOUND" {
		t.Fatalf("from another channel: %v", err)
	}
	w.ok(w.svc.Remove(ctx, w.tenant, w.ann, w.room, hook.Source.ID))
	w.ok(w.svc.TakeOut(ctx, w.tenant, w.bob, app.ID))
}
