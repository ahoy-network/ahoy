package noticesvc_test

import (
	"context"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/message/adapters/messagemem"
	"github.com/ahoy-network/ahoy/server/internal/message/messagesvc"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/notice/adapters/noticemem"
	"github.com/ahoy-network/ahoy/server/internal/notice/noticesvc"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/person/adapters/personmem"
	"github.com/ahoy-network/ahoy/server/internal/person/personsvc"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/room/adapters/roommem"
	"github.com/ahoy-network/ahoy/server/internal/room/roomsvc"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teamfake"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacemem"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacesvc"
)

var ctx = context.Background()

// places answers for the team: who is away may do nothing.
type places struct {
	team.Places
	away map[identity.UserID]bool
	err  error
}

func (p *places) Recent(_ context.Context, _ identity.TenantID, user identity.UserID) (team.Standing, error) {
	return team.Standing{Active: !p.away[user], Permissions: []permission.Permission{permission.MessageSend}}, p.err
}

func code(err error) string {
	var ex *errx.Error
	if errx.As(err, &ex) {
		return ex.Code
	}
	return ""
}

// world is a room owned by ann, with bob in it.
type world struct {
	t        *testing.T
	svc      *noticesvc.Service
	rooms    *roomsvc.Service
	messages *messagesvc.Service
	places   *places
	events   *eventtest.Recorder
	now      time.Time
	tenant   identity.TenantID
	room     identity.RoomID
	bobIn    identity.MemberID
	ann, bob identity.UserID
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{
		t: t, places: &places{away: map[identity.UserID]bool{}}, events: &eventtest.Recorder{}, now: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		tenant: identity.NewTenantID(), ann: identity.NewUserID(), bob: identity.NewUserID(),
	}
	people, quiet, plans := personmem.New(), &eventtest.Recorder{}, platformoss.UnlimitedPlans{}
	for h, id := range map[string]identity.UserID{"ann": w.ann, "bob": w.bob} {
		_, err := people.Create(ctx, person.Person{Tenant: w.tenant, User: id, Handle: h, Profile: person.Profile{Name: "Name " + h}})
		w.ok(err)
	}
	w.rooms = roomsvc.New(roomsvc.Deps{
		Repository: roommem.New(), People: personsvc.New(people, txn.Inline{}, quiet), Workspaces: workspacesvc.New(workspacemem.New(), plans, txn.Inline{}, quiet),
		Plans: plans, Guests: teamfake.Guests{}, Tx: txn.Inline{}, Events: quiet,
	})
	r, err := w.rooms.Create(ctx, w.tenant, w.ann, room.Settings{Slug: "launch", Name: "Launch"})
	w.ok(err)
	w.room = r.ID
	bob, err := w.rooms.AddPerson(ctx, w.tenant, w.ann, r.ID, room.AddPerson{User: w.bob, Role: room.RoleMember})
	w.ok(err)
	w.bobIn = bob.ID
	w.messages = messagesvc.New(messagesvc.Deps{Repository: messagemem.New(), Rooms: w.rooms, Tx: txn.Inline{}, Events: quiet})
	w.svc = noticesvc.New(noticesvc.Deps{
		Repository: noticemem.New(), Rooms: w.rooms, Messages: w.messages, Places: w.places, Tx: txn.Inline{}, Events: w.events,
	}).WithClock(func() time.Time { return w.now })
	return w
}

func (w *world) ok(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

// said returns what is in the room.
func (w *world) said() []message.View {
	w.t.Helper()
	page, err := w.messages.List(ctx, w.tenant, room.Participant{User: w.ann}, w.room, message.Range{})
	w.ok(err)
	return page.Items
}

func (w *world) source(name string) notice.Issued {
	w.t.Helper()
	x, err := w.svc.Create(ctx, w.tenant, w.ann, w.room, notice.Create{Name: name})
	w.ok(err)
	return x
}

func TestANoticeIsPostedInTheNameOfItsSystem(t *testing.T) {
	w := newWorld(t)
	x := w.source(" Sentry ")
	w.ok(w.svc.Receive(ctx, x.Secret, notice.Send{Body: []byte(`{"text":"down, @bob"}`), Key: "1"}))
	w.ok(w.svc.Receive(ctx, x.Secret, notice.Send{Body: []byte(`{"text":"down, @bob"}`), Key: "1"}))
	w.ok(w.svc.Receive(ctx, w.source("Grafana").Secret, notice.Send{Body: []byte("disk"), Key: "1"}))
	said := w.said()
	if len(said) != 2 || said[0].Body != "down, @bob" || said[0].By.Name != "Sentry" || said[0].By.Handle != "" || said[0].AuthorKind() != message.KindNotice {
		t.Fatalf("got %+v", said)
	}
	if len(said[0].Mentions) != 0 {
		t.Error("a notice calls nobody")
	}
	if a := said[0].Actions; len(a) != 1 || a[0] != message.ActionDelete {
		t.Errorf("nobody rewrites what a system said: %v", a)
	}
	page, err := w.svc.List(ctx, w.tenant, w.ann, w.room, query.Pagination{})
	w.ok(err)
	if len(page.Items) != 2 || page.Items[1].By.Name != "Name ann" || page.Items[1].Silent || page.Items[1].LastUsedAt == nil {
		t.Fatalf("got %+v", page.Items)
	}
}

func TestOnlyWhoManagesTheChannelLetsASystemIn(t *testing.T) {
	w := newWorld(t)
	x := w.source("Sentry")
	_, err := w.svc.Create(ctx, w.tenant, w.bob, w.room, notice.Create{Name: "Mine"})
	_, listed := w.svc.List(ctx, w.tenant, w.bob, w.room, query.Pagination{})
	for what, err := range map[string]error{"create": err, "list": listed, "remove": w.svc.Remove(ctx, w.tenant, w.bob, w.room, x.Source.ID)} {
		if code(err) != "FORBIDDEN" {
			t.Errorf("%s: %v", what, err)
		}
	}
	w.ok(w.svc.Remove(ctx, w.tenant, w.ann, w.room, x.Source.ID))
	if err := w.svc.Receive(ctx, x.Secret, notice.Send{Body: []byte("hi")}); code(err) != "NOT_FOUND" {
		t.Errorf("a removed address: %v", err)
	}
	if got := w.events.Types(); len(got) != 2 || got[0] != notice.EventSourceCreated || got[1] != notice.EventSourceRemoved {
		t.Errorf("events: %v", got)
	}
}

func TestASystemSpeaksOnlyWhileWhoLetItInMay(t *testing.T) {
	w := newWorld(t)
	_, err := w.rooms.ChangeRole(ctx, w.tenant, w.ann, w.room, w.bobIn, room.ChangeRole{Role: room.RoleAdmin})
	w.ok(err)
	x, err := w.svc.Create(ctx, w.tenant, w.bob, w.room, notice.Create{Name: "CI"})
	w.ok(err)
	send := func() error { return w.svc.Receive(ctx, x.Secret, notice.Send{Body: []byte("hi")}) }
	w.ok(send())
	w.places.away[w.bob] = true
	if err := send(); code(err) != "FORBIDDEN" {
		t.Errorf("out of the server: %v", err)
	}
	w.places.away[w.bob], w.places.err = false, errx.External("iamkit is down")
	if err := send(); code(err) != string(errx.TypeExternal) {
		t.Errorf("not known: %v", err)
	}
	w.places.err = nil
	w.ok(w.rooms.RemoveMember(ctx, w.tenant, w.ann, w.room, w.bobIn))
	if err := send(); code(err) != "FORBIDDEN" {
		t.Errorf("out of the channel: %v", err)
	}
	page, err := w.svc.List(ctx, w.tenant, w.ann, w.room, query.Pagination{})
	w.ok(err)
	if len(page.Items) != 1 || !page.Items[0].Silent {
		t.Errorf("whoever manages the channel sees why: %+v", page.Items)
	}
	if n := len(w.said()); n != 1 {
		t.Errorf("%d messages", n)
	}
}

func TestASystemThatDoesNotStop(t *testing.T) {
	w := newWorld(t)
	x := w.source("Loop")
	for range notice.PerMinute {
		w.ok(w.svc.Receive(ctx, x.Secret, notice.Send{Body: []byte("again")}))
	}
	if err := w.svc.Receive(ctx, x.Secret, notice.Send{Body: []byte("again")}); code(err) != "RATE_LIMITED" {
		t.Fatalf("got %v", err)
	}
	w.now = w.now.Add(time.Minute)
	w.ok(w.svc.Receive(ctx, x.Secret, notice.Send{Body: []byte("again")}))
}
