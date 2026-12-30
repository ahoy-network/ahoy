package noticesvc_test

import (
	"io"
	"strconv"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// app is a connector that ann let in.
func (w *world) app(name string) notice.Source {
	w.t.Helper()
	x, err := w.svc.Create(ctx, w.tenant, w.ann, w.room, notice.Create{Name: name, Kind: notice.KindApp})
	w.ok(err)
	got, err := w.svc.Authenticate(ctx, x.Secret)
	w.ok(err)
	return got
}

func (w *world) say(app notice.Source, in notice.Incoming) message.View {
	w.t.Helper()
	id, err := w.svc.Say(ctx, app, in)
	w.ok(err)
	v, err := w.messages.Get(ctx, w.tenant, room.Participant{User: w.ann}, w.room, id)
	w.ok(err)
	return v
}

// write is what a person says; what follows from it is what the events do.
func (w *world) write(who identity.UserID, thread identity.MessageID, body string, outside bool, files ...identity.FileID) message.View {
	w.t.Helper()
	v, err := w.messages.Post(ctx, w.tenant, room.Participant{User: who}, w.room, message.Post{Body: body, Thread: thread, ToOutside: outside, Files: files})
	w.ok(err)
	w.ok(w.svc.Queue(ctx, w.tenant, v.ID))
	return v
}

func (w *world) outbox(app notice.Source) []notice.Outgoing {
	w.t.Helper()
	got, err := w.svc.Outbox(ctx, app, time.Millisecond)
	w.ok(err)
	return got.Messages
}

func (w *world) upload(by file.By, name, content string) identity.FileID {
	w.t.Helper()
	f, err := w.files.Start(ctx, w.tenant, by, file.Upload{Name: name, Size: int64(len(content))})
	w.ok(err)
	_, err = w.files.Append(ctx, w.tenant, by, f.ID, file.Part{Data: []byte(content)})
	w.ok(err)
	return f.ID
}

func TestSomeoneOutsideWritesInAChannel(t *testing.T) {
	w := newWorld(t)
	app := w.app("WhatsApp")
	f, err := w.svc.StartFile(ctx, app, file.Upload{Name: "shoes.txt", Size: 5})
	w.ok(err)
	_, err = w.svc.AppendFile(ctx, app, f.ID, file.Part{Data: []byte("shoes")})
	w.ok(err)
	in := notice.Incoming{ID: "1", Thread: "519", From: "Ana\nPérez", FromID: "519", Text: "@bob got these?", Files: []identity.FileID{f.ID}}
	first := w.say(app, in)
	if again := w.say(app, in); again.ID != first.ID || len(w.said()) != 1 {
		t.Fatal("it was posted twice")
	}
	if first.By.Name != "Ana Pérez · WhatsApp" || first.By.Handle != "" || first.AuthorKind() != message.KindOutside || first.Outside != "Ana Pérez" ||
		len(first.Mentions) != 0 || len(first.Files) != 1 || first.Writer() != "" || first.Body != "@bob got these?" {
		t.Fatalf("got %+v", first)
	}
	second := w.say(app, notice.Incoming{ID: "2", Thread: "519", From: "Ana Pérez", FromID: "519", Text: "hello?"})
	ours := w.say(app, notice.Incoming{ID: "3", Thread: "519", From: "Luis", FromID: "me", Ours: true, Text: "one moment"})
	if second.Thread != first.ID || ours.Thread != first.ID || !ours.Ours || ours.Outside != "Ana Pérez" || ours.GoesOn() || !second.GoesOn() {
		t.Fatalf("got %+v and %+v", second, ours)
	}
	if note := w.say(app, notice.Incoming{ID: "4", Text: "the phone is off"}); note.Outside != "" || note.AuthorKind() != message.KindNotice {
		t.Fatalf("got %+v", note)
	}
	for name, bad := range map[string]notice.Incoming{
		"no id":           {Thread: "1", Text: "hi"},
		"nothing":         {ID: "9"},
		"ours, by nobody": {ID: "9", Ours: true, Text: "hi"},
	} {
		if _, err := w.svc.Say(ctx, app, bad); code(err) != "VALIDATION" {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestOnlyWhatIsMarkedGoesOutside(t *testing.T) {
	w := newWorld(t)
	app, other := w.app("WhatsApp"), w.app("Shop")
	ana := w.say(app, notice.Incoming{ID: "1", Thread: "519", From: "Ana", FromID: "519", Text: "hi"})
	luis := w.say(app, notice.Incoming{ID: "2", Thread: "520", From: "Luis", FromID: "520", Text: "hi"})
	alone := w.write(w.bob, identity.MessageID{}, "good morning", false)
	w.write(w.bob, ana.ID, "she always asks this", false)
	if got := w.outbox(app); len(got) != 0 {
		t.Fatalf("it left Ahoy: %+v", got)
	}
	for name, thread := range map[string]identity.MessageID{"no thread": {}, "a thread of the team": alone.ID} {
		if _, err := w.messages.Post(ctx, w.tenant, room.Participant{User: w.bob}, w.room, message.Post{Body: "hi", Thread: thread, ToOutside: true}); code(err) != "VALIDATION" {
			t.Errorf("%s: %v", name, err)
		}
	}

	photo := w.upload(file.By{User: w.bob}, "photo.txt", "a photo")
	one := w.write(w.bob, ana.ID, "yes, in 38", true, photo)
	two := w.write(w.bob, ana.ID, "shall I keep them?", true)
	three := w.write(w.ann, luis.ID, "hi Luis", true)
	if a := one.Actions; len(a) != 1 || a[0] != message.ActionDelete {
		t.Errorf("what went out is not edited: %v", a)
	}
	got := w.outbox(app)
	if len(got) != 2 || got[0].ID != one.ID || got[0].Thread != "519" || got[0].Text != "yes, in 38" || got[0].By != "Name bob" || len(got[0].Files) != 1 || got[1].ID != three.ID {
		t.Fatalf("one of each thread, in order: %+v", got)
	}
	if len(w.outbox(app)) != 0 || len(w.outbox(other)) != 0 {
		t.Fatal("it was given twice, or to another connector")
	}

	_, content, err := w.svc.File(ctx, app, photo)
	w.ok(err)
	if raw, err := io.ReadAll(content); err != nil || string(raw) != "a photo" {
		t.Fatalf("got %q %v", raw, err)
	}
	inside := w.upload(file.By{User: w.bob}, "prices.txt", "secret")
	w.write(w.bob, ana.ID, "our prices", false, inside)
	for name, err := range map[string]error{
		"a file that stays here":       second(w.svc.File(ctx, app, inside)),
		"a file for another connector": second(w.svc.File(ctx, other, photo)),
	} {
		if code(err) != "NOT_FOUND" {
			t.Errorf("%s: %v", name, err)
		}
	}

	w.now = w.now.Add(notice.TakenFor)
	if got = w.outbox(app); len(got) != 2 || got[0].ID != one.ID {
		t.Fatalf("what nobody settled is given again: %+v", got)
	}
	sent, late := message.Delivered{State: message.DeliverySent}, message.Delivered{State: message.DeliveryFailed, Error: "late"}
	settle := func(want string, app notice.Source, id identity.MessageID, d message.Delivered) {
		t.Helper()
		if got := code(w.svc.Settle(ctx, app, id, d)); got != want {
			t.Errorf("%+v: %q, want %q", d, got, want)
		}
	}
	settle("NOT_FOUND", other, one.ID, late)
	settle("NOT_FOUND", app, identity.NewMessageID(), sent)
	settle("NOT_FOUND", app, ana.ID, sent)
	settle("VALIDATION", app, one.ID, message.Delivered{State: message.DeliveryFailed})
	settle("VALIDATION", app, one.ID, message.Delivered{State: message.DeliverySent, Error: "?"})
	w.ok(w.svc.Settle(ctx, app, one.ID, sent))
	w.ok(w.svc.Settle(ctx, app, one.ID, sent))
	settle("CONFLICT", app, one.ID, late)
	w.ok(w.svc.Settle(ctx, app, three.ID, message.Delivered{State: message.DeliveryFailed, Error: "blocked"}))
	if v := w.get(one.ID); v.Delivery != message.DeliverySent {
		t.Fatalf("got %+v", v)
	}
	if v := w.get(three.ID); v.Delivery != message.DeliveryFailed || v.DeliveryError != "blocked" {
		t.Fatalf("got %+v", v)
	}
	w.ok(w.messages.Delete(ctx, w.tenant, room.Participant{User: w.bob}, w.room, two.ID))
	if got := w.outbox(app); len(got) != 0 {
		t.Fatalf("a deleted message was sent: %+v", got)
	}
	w.ok(w.svc.Settle(ctx, app, two.ID, sent))
}

func second[A, B any](_ A, _ B, err error) error { return err }

func (w *world) get(id identity.MessageID) message.View {
	w.t.Helper()
	v, err := w.messages.Get(ctx, w.tenant, room.Participant{User: w.ann}, w.room, id)
	w.ok(err)
	return v
}

func TestAConnectorThatIsRemovedLeavesNothingWaiting(t *testing.T) {
	w := newWorld(t)
	app := w.app("WhatsApp")
	ana := w.say(app, notice.Incoming{ID: "1", Thread: "519", From: "Ana", FromID: "519", Text: "hi"})
	before := w.write(w.bob, ana.ID, "hi Ana", true)
	w.ok(w.svc.Remove(ctx, w.tenant, w.ann, w.room, app.ID))
	after := w.write(w.bob, ana.ID, "are you there?", true)
	for _, m := range []message.View{before, after} {
		if v := w.get(m.ID); v.Delivery != message.DeliveryFailed || v.DeliveryError == "" {
			t.Errorf("got %+v", v)
		}
	}
}

func TestNobodyInCharge(t *testing.T) {
	w := newWorld(t)
	app := w.app("WhatsApp")
	w.places.away[w.ann] = true
	in := notice.Incoming{ID: "1", Thread: "519", From: "Ana", FromID: "519", Text: "hi"}
	if _, err := w.svc.Say(ctx, app, in); code(err) != "NOBODY_IN_CHARGE" {
		t.Fatalf("got %v", err)
	}
	if err := w.svc.Adopt(ctx, w.tenant, w.bob, w.room, app.ID); code(err) != "FORBIDDEN" {
		t.Fatalf("only who manages the channel takes charge: %v", err)
	}
	_, err := w.rooms.ChangeRole(ctx, w.tenant, w.ann, w.room, w.bobIn, room.ChangeRole{Role: room.RoleAdmin})
	w.ok(err)
	w.ok(w.svc.Adopt(ctx, w.tenant, w.bob, w.room, app.ID))
	page, err := w.svc.List(ctx, w.tenant, w.bob, w.room, query.Pagination{})
	w.ok(err)
	app = page.Items[0].Source
	if app.CreatedBy != w.bob {
		t.Fatalf("got %+v", app)
	}
	w.say(app, in)
}

func TestKeysAndAddressesAreNotTheSame(t *testing.T) {
	w := newWorld(t)
	hook := w.source("Sentry")
	app, err := w.svc.Create(ctx, w.tenant, w.ann, w.room, notice.Create{Name: "Shop", Kind: notice.KindApp})
	w.ok(err)
	for _, key := range []string{"", hook.Secret, "ahc_" + hook.Secret[4:], app.Secret + "x"} {
		if _, err := w.svc.Authenticate(ctx, key); code(err) != "AUTHORIZATION" {
			t.Errorf("%.8q: %v", key, err)
		}
	}
	for _, address := range []string{app.Secret, "ahn_" + app.Secret[4:]} {
		if err := w.svc.Receive(ctx, address, notice.Send{Body: []byte("hi")}); code(err) != "NOT_FOUND" {
			t.Errorf("%.8q: %v", address, err)
		}
	}
}

func TestOnePersonDoesNotUseUpAConnector(t *testing.T) {
	w := newWorld(t)
	app := w.app("WhatsApp")
	n := 0
	repeat := func(id, thread string) (identity.MessageID, error) {
		return w.svc.Say(ctx, app, notice.Incoming{ID: id, Thread: thread, From: "Ana", FromID: "519", Text: "hi"})
	}
	say := func(thread string) error {
		n++
		_, err := repeat(strconv.Itoa(n), thread)
		return err
	}
	w.ok(say("519")) // begins the thread
	first, err := repeat("1", "519")
	w.ok(err)
	for range notice.ThreadPerMinute - 1 {
		w.ok(say("519"))
	}
	if err := say("519"); code(err) != "RATE_LIMITED" {
		t.Fatalf("got %v", err)
	}
	if again, err := repeat("1", "519"); err != nil || again != first {
		t.Errorf("one that arrived is not refused: %v %v", again, err)
	}
	w.ok(say("520"))
}
