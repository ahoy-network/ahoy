package schedulesvc_test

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
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/person/adapters/personmem"
	"github.com/ahoy-network/ahoy/server/internal/person/personsvc"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/room/adapters/roommem"
	"github.com/ahoy-network/ahoy/server/internal/room/roomsvc"
	"github.com/ahoy-network/ahoy/server/internal/schedule"
	"github.com/ahoy-network/ahoy/server/internal/schedule/adapters/schedulemem"
	"github.com/ahoy-network/ahoy/server/internal/schedule/schedulesvc"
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
	svc      *schedulesvc.Service
	rooms    *roomsvc.Service
	messages *messagesvc.Service
	places   *places
	repo     *schedulemem.Repository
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
		t: t, repo: schedulemem.New(), places: &places{away: map[identity.UserID]bool{}}, events: &eventtest.Recorder{}, now: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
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
	w.svc = schedulesvc.New(schedulesvc.Deps{
		Repository: w.repo, Finder: w.repo, Rooms: w.rooms, Messages: w.messages, Places: w.places, Tx: txn.Inline{}, Events: w.events,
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

var (
	daily = schedule.When{Zone: "UTC", Clock: "09:00", Days: []time.Weekday{0, 1, 2, 3, 4, 5, 6}}
	once  = schedule.When{Zone: "UTC", Clock: "09:00", Day: "2026-01-02"}
)

func (w *world) leave(who identity.UserID, body string, when schedule.When) schedule.Schedule {
	w.t.Helper()
	s, err := w.svc.Create(ctx, w.tenant, who, w.room, schedule.Create{Body: body, When: when})
	w.ok(err)
	return s
}

func (w *world) send(at string, want int) {
	w.t.Helper()
	now, err := time.Parse(time.RFC3339, at)
	w.ok(err)
	w.now = now
	if n, err := w.svc.SendDue(ctx); err != nil || n != want {
		w.t.Fatalf("at %s: sent %d %v, want %d", at, n, err, want)
	}
}

func (w *world) left(who identity.UserID) []schedule.Schedule {
	w.t.Helper()
	page, err := w.svc.List(ctx, w.tenant, who, w.room, query.Pagination{})
	w.ok(err)
	return page.Items
}

func TestWhatWasLeftIsSentByItsAuthorAtItsTime(t *testing.T) {
	w := newWorld(t)
	w.leave(w.ann, "daily? @bob", daily)
	w.leave(w.bob, "only today", once)
	w.send("2026-01-02T08:59:59Z", 0)
	w.send("2026-01-02T09:00:00Z", 2)
	w.send("2026-01-02T09:00:05Z", 0)
	for _, m := range w.said() {
		if !m.Scheduled || (m.Body == "only today") != (m.Author.User == w.bob) {
			t.Errorf("got %+v", m)
		}
		if m.Author.User == w.ann && len(m.Mentions) != 1 {
			t.Error("it is a message of hers, so it calls whom it names")
		}
	}
	if len(w.left(w.bob)) != 0 || len(w.left(w.ann)) != 1 {
		t.Error("only what repeats stays")
	}
	// Three days without a server are one message, not three.
	w.send("2026-01-05T12:00:00Z", 1)
	if next := w.left(w.ann)[0].NextAt; next.Format(time.RFC3339) != "2026-01-06T09:00:00Z" {
		t.Errorf("next: %v", next)
	}
	if n := len(w.said()); n != 3 {
		t.Errorf("%d messages", n)
	}
}

func TestAReplicaThatDiesSendingRepeatsNothing(t *testing.T) {
	w := newWorld(t)
	s := w.leave(w.ann, "hello", once)
	// Another replica took it and posted it, and never said so.
	w.now = s.NextAt
	until := w.now.Add(time.Minute)
	s.ClaimedUntil = &until
	w.ok(w.repo.Update(ctx, s))
	_, err := w.messages.Post(ctx, w.tenant, room.Participant{User: w.ann}, w.room, message.Post{Body: "hello", ClientKey: s.ClientKey(), Scheduled: true})
	w.ok(err)
	w.send("2026-01-02T09:00:30Z", 0)
	w.send("2026-01-02T09:01:00Z", 1)
	if len(w.said()) != 1 || len(w.left(w.ann)) != 0 {
		t.Errorf("%d messages, %d left", len(w.said()), len(w.left(w.ann)))
	}
}

func TestItStopsWhenItsAuthorMayNotWrite(t *testing.T) {
	w := newWorld(t)
	w.leave(w.ann, "from ann", daily)
	w.leave(w.bob, "from bob", daily)
	w.places.err = errx.External("iamkit is down")
	w.now = time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC)
	if n, err := w.svc.SendDue(ctx); err == nil || n != 0 {
		t.Fatalf("not known is not a no: %d %v", n, err)
	}
	w.places.err, w.places.away[w.ann] = nil, true
	w.ok(w.rooms.RemoveMember(ctx, w.tenant, w.ann, w.room, w.bobIn))
	w.send("2026-01-02T09:02:00Z", 0)
	w.send("2026-01-03T09:00:00Z", 0)
	if left := w.left(w.ann); len(left) != 1 || left[0].StoppedAt == nil {
		t.Errorf("she sees that it stopped: %+v", left)
	}
	stopped := 0
	for _, e := range w.events.Types() {
		if e == schedule.EventStopped {
			stopped++
		}
	}
	if stopped != 2 || len(w.said()) != 0 {
		t.Errorf("%d stopped, %d messages", stopped, len(w.said()))
	}
}

func TestEachPersonHasTheirOwn(t *testing.T) {
	w := newWorld(t)
	s := w.leave(w.ann, "mine", daily)
	if len(w.left(w.bob)) != 0 {
		t.Error("bob sees hers")
	}
	if err := w.svc.Delete(ctx, w.tenant, w.bob, w.room, s.ID); code(err) != "NOT_FOUND" {
		t.Errorf("bob deletes hers: %v", err)
	}
	w.ok(w.svc.Delete(ctx, w.tenant, w.ann, w.room, s.ID))
	w.now = s.NextAt
	if _, err := w.svc.Create(ctx, w.tenant, w.ann, w.room, schedule.Create{Body: "late", When: once}); code(err) != "VALIDATION" {
		t.Errorf("a time that passed: %v", err)
	}
	_, err := w.rooms.ChangeRole(ctx, w.tenant, w.ann, w.room, w.bobIn, room.ChangeRole{Role: room.RoleObserver})
	w.ok(err)
	if _, err := w.svc.Create(ctx, w.tenant, w.bob, w.room, schedule.Create{Body: "hi", When: daily}); code(err) != "FORBIDDEN" {
		t.Errorf("who only reads: %v", err)
	}
}
