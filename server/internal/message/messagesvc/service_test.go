package messagesvc_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/message/adapters/messagemem"
	"github.com/ahoy-network/ahoy/server/internal/message/messagesvc"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/person/adapters/personmem"
	"github.com/ahoy-network/ahoy/server/internal/person/personsvc"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/room/adapters/roommem"
	"github.com/ahoy-network/ahoy/server/internal/room/roomsvc"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teamfake"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacemem"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacesvc"
)

var ctx = context.Background()

// world is a private room where everyone is called after their role, except
// outsider. bot is member's agent, and muted is observer's.
type world struct {
	t      *testing.T
	svc    *messagesvc.Service
	rooms  *roomsvc.Service
	events *eventtest.Recorder
	tenant identity.TenantID
	room   identity.RoomID
	who    map[string]room.Participant
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, events: &eventtest.Recorder{}, tenant: identity.NewTenantID(), who: map[string]room.Participant{}}
	people := personmem.New()
	for _, h := range []string{"owner", "admin", "member", "observer", "outsider"} {
		w.who[h] = room.Participant{User: identity.NewUserID()}
		_, err := people.Create(ctx, person.Person{Tenant: w.tenant, User: w.who[h].User, Handle: h, Profile: person.Profile{Name: "Name " + h}})
		w.ok(err)
	}
	quiet, plans := &eventtest.Recorder{}, platformoss.UnlimitedPlans{}
	workspaces := workspacesvc.New(workspacemem.New(), plans, txn.Inline{}, quiet)
	w.rooms = roomsvc.New(roomsvc.Deps{
		Guests: teamfake.Guests{}, Repository: roommem.New(), People: personsvc.New(people, txn.Inline{}, quiet), Workspaces: workspaces,
		Plans: plans, Tx: txn.Inline{}, Events: quiet,
	})
	owner := w.who["owner"].User
	r, err := w.rooms.Create(ctx, w.tenant, owner, room.Settings{Slug: "launch", Name: "Launch"})
	w.ok(err)
	w.room = r.ID
	for _, role := range []room.Role{room.RoleAdmin, room.RoleMember, room.RoleObserver} {
		_, err := w.rooms.AddPerson(ctx, w.tenant, owner, r.ID, room.AddPerson{User: w.who[string(role)].User, Role: role})
		w.ok(err)
	}
	bot, err := workspaces.Create(ctx, w.tenant, w.who["member"].User, workspace.Create{Handle: "laptop", Name: "Laptop"})
	w.ok(err)
	_, err = w.rooms.AddAgent(ctx, w.tenant, w.who["member"].User, r.ID, room.AddAgent{Workspace: bot.ID})
	w.ok(err)
	w.who["bot"] = room.Participant{User: w.who["member"].User, Workspace: bot.ID}
	w.svc = messagesvc.New(messagesvc.Deps{Repository: messagemem.New(), Rooms: w.rooms, Tx: txn.Inline{}, Events: w.events})
	return w
}

func (w *world) ok(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) say(who, body string) message.View {
	w.t.Helper()
	v, err := w.svc.Post(ctx, w.tenant, w.who[who], w.room, message.Post{Body: body})
	w.ok(err)
	return v
}

func (w *world) reply(who string, to identity.MessageID, body string) message.View {
	w.t.Helper()
	v, err := w.svc.Post(ctx, w.tenant, w.who[who], w.room, message.Post{Body: body, Thread: to})
	w.ok(err)
	return v
}

func (w *world) get(id identity.MessageID) message.View {
	w.t.Helper()
	v, err := w.svc.Get(ctx, w.tenant, w.who["owner"], w.room, id)
	w.ok(err)
	return v
}

func code(err error) string {
	var ex *errx.Error
	if errors.As(err, &ex) {
		return ex.Code
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

func TestWhoMayDoWhat(t *testing.T) {
	const (
		yes = ""
		no  = "FORBIDDEN"
		nf  = "NOT_FOUND"
	)
	actors := []string{"owner", "admin", "member", "observer", "bot", "outsider"}
	edit := func(author string) func(*world, room.Participant) error {
		return func(w *world, me room.Participant) error {
			m := w.say(author, "hello")
			_, err := w.svc.Edit(ctx, w.tenant, me, w.room, m.ID, message.Edit{Body: "changed"})
			return err
		}
	}
	remove := func(author string) func(*world, room.Participant) error {
		return func(w *world, me room.Participant) error {
			return w.svc.Delete(ctx, w.tenant, me, w.room, w.say(author, "hello").ID)
		}
	}
	for _, tc := range []struct {
		action string
		run    func(*world, room.Participant) error
		want   [6]string
	}{
		{"post", func(w *world, me room.Participant) error {
			_, err := w.svc.Post(ctx, w.tenant, me, w.room, message.Post{Body: "hello"})
			return err
		}, [6]string{yes, yes, yes, no, yes, nf}},
		{"list", func(w *world, me room.Participant) error {
			_, err := w.svc.List(ctx, w.tenant, me, w.room, message.Range{})
			return err
		}, [6]string{yes, yes, yes, yes, yes, nf}},
		{"changes", func(w *world, me room.Participant) error {
			_, err := w.svc.Changes(ctx, w.tenant, me, w.room, 0, 0)
			return err
		}, [6]string{yes, yes, yes, yes, yes, nf}},
		{"get", func(w *world, me room.Participant) error {
			_, err := w.svc.Get(ctx, w.tenant, me, w.room, w.say("member", "hello").ID)
			return err
		}, [6]string{yes, yes, yes, yes, yes, nf}},
		{"edit member's", edit("member"), [6]string{no, no, yes, no, no, nf}},
		{"edit bot's", edit("bot"), [6]string{no, no, no, no, yes, nf}},
		{"delete member's", remove("member"), [6]string{yes, yes, yes, no, no, nf}},
		{"delete bot's", remove("bot"), [6]string{yes, yes, yes, no, yes, nf}},
		{"delete owner's", remove("owner"), [6]string{yes, yes, no, no, no, nf}},
	} {
		for i, actor := range actors {
			t.Run(tc.action+"/"+actor, func(t *testing.T) {
				w := newWorld(t)
				if got := code(tc.run(w, w.who[actor])); got != tc.want[i] {
					t.Fatalf("got %q, want %q", got, tc.want[i])
				}
			})
		}
	}
}

func TestAnAgentSigns(t *testing.T) {
	w := newWorld(t)
	v, err := w.svc.Post(ctx, w.tenant, w.who["bot"], w.room, message.Post{Body: "done", Tool: "claude-code"})
	w.ok(err)
	want := message.Author{Tenant: w.tenant, Participant: w.who["bot"], Tool: "claude-code"}
	if v.Author != want || v.By.Handle != "member/laptop" || v.By.Name != "Laptop" {
		t.Fatalf("author: %+v %+v", v.Author, v.By)
	}
	e := w.events.Events()[0]
	if e.Actor.Workspace != want.Workspace || e.Actor.User != want.User {
		t.Fatalf("actor: %+v", e.Actor)
	}
}

func TestEventsCarryNoText(t *testing.T) {
	w := newWorld(t)
	m := w.say("member", "secret plan for @owner")
	_, err := w.svc.Edit(ctx, w.tenant, w.who["member"], w.room, m.ID, message.Edit{Body: "secret plan for @admin"})
	w.ok(err)
	w.ok(w.svc.Delete(ctx, w.tenant, w.who["owner"], w.room, m.ID))
	if got := w.events.Types(); !reflect.DeepEqual(got, []string{message.EventPosted, message.EventEdited, message.EventDeleted}) {
		t.Fatalf("events: %v", got)
	}
	for _, e := range w.events.Events() {
		if strings.Contains(string(e.Payload)+e.Summary, "secret") {
			t.Errorf("%s has the text: %s %s", e.Type, e.Summary, e.Payload)
		}
	}
}

func TestEditMentionsAndDelete(t *testing.T) {
	w := newWorld(t)
	m := w.say("member", " hi @owner and @outsider ")
	if m.Body != "hi @owner and @outsider" || len(m.Mentions) != 1 || m.Mentions[0].Participant != w.who["owner"] {
		t.Fatalf("posted: %+v", m)
	}
	edited, err := w.svc.Edit(ctx, w.tenant, w.who["member"], w.room, m.ID, message.Edit{Body: "hi @member/laptop"})
	w.ok(err)
	if edited.EditedAt == nil || edited.Rev <= m.Rev || edited.Seq != m.Seq || edited.Mentions[0].Participant != w.who["bot"] {
		t.Fatalf("edited: %+v", edited)
	}
	same, err := w.svc.Edit(ctx, w.tenant, w.who["member"], w.room, m.ID, message.Edit{Body: "hi @member/laptop"})
	w.ok(err)
	if same.Rev != edited.Rev || len(w.events.Types()) != 2 {
		t.Fatalf("an edit that changes nothing: %+v", same)
	}
	for range 2 { // deleting twice is fine
		w.ok(w.svc.Delete(ctx, w.tenant, w.who["member"], w.room, m.ID))
	}
	gone := w.get(m.ID)
	if gone.DeletedAt == nil || gone.Body != "" || len(gone.Mentions) != 0 || len(gone.Actions) != 0 || len(w.events.Types()) != 3 {
		t.Fatalf("deleted: %+v", gone)
	}
	if _, err := w.svc.Edit(ctx, w.tenant, w.who["member"], w.room, m.ID, message.Edit{Body: "back"}); code(err) != "CONFLICT" {
		t.Fatalf("editing a deleted message: %v", err)
	}
}

func TestThreads(t *testing.T) {
	w := newWorld(t)
	root := w.say("owner", "root")
	first := w.reply("member", root.ID, "one")
	w.reply("bot", root.ID, "two")
	got := w.get(root.ID)
	if got.Replies != 2 || got.LastReplyAt == nil || got.Rev <= first.Rev {
		t.Fatalf("root: %+v", got)
	}
	w.ok(w.svc.Delete(ctx, w.tenant, w.who["member"], w.room, first.ID))
	if got := w.get(root.ID); got.Replies != 1 {
		t.Fatalf("after deleting one: %+v", got)
	}
	main, err := w.svc.List(ctx, w.tenant, w.who["observer"], w.room, message.Range{})
	w.ok(err)
	thread, err := w.svc.List(ctx, w.tenant, w.who["observer"], w.room, message.Range{Thread: root.ID})
	w.ok(err)
	if len(main.Items) != 1 || len(thread.Items) != 2 || main.Seq != 3 {
		t.Fatalf("%+v\n%+v", main, thread)
	}
	for what, tc := range map[string]struct {
		to   identity.MessageID
		want string
	}{"a reply": {first.ID, "VALIDATION"}, "nothing": {identity.NewMessageID(), "NOT_FOUND"}} {
		if _, err := w.svc.Post(ctx, w.tenant, w.who["member"], w.room, message.Post{Body: "x", Thread: tc.to}); code(err) != tc.want {
			t.Errorf("a thread on %s: %v", what, err)
		}
	}
}

func TestReadingAThread(t *testing.T) {
	w := newWorld(t)
	w.svc.WithClock(func() time.Time { return time.Now().Add(time.Minute) }) // after everyone joined
	root := w.say("owner", "root")
	first := w.reply("member", root.ID, "one")
	last := w.reply("bot", root.ID, "two")
	owner := w.who["owner"].User
	talk := func() *message.Talk {
		t.Helper()
		found, err := w.svc.Activity(ctx, w.tenant, owner, message.ActivityThread, query.Pagination{})
		w.ok(err)
		if len(found.Items) != 1 || found.Items[0].ID != root.ID || found.Items[0].Talk == nil {
			t.Fatalf("threads: %+v", found)
		}
		if found.Items[0].Unread != (found.Items[0].Talk.Unread > 0) {
			t.Fatalf("unread: %+v", found)
		}
		return found.Items[0].Talk
	}
	if got := talk(); got.Unread != 2 || len(got.Authors) != 2 || got.Authors[0].ID != last.ID || got.Authors[1].By.Handle != first.By.Handle {
		t.Fatalf("summed up: %+v", got)
	}
	read := func(user identity.UserID, input message.Read) error {
		return w.svc.MarkRead(ctx, w.tenant, user, w.room, input)
	}
	w.ok(read(owner, message.Read{Seq: last.Seq}))
	for m, want := range map[*message.View]bool{&root: true, &last: false} {
		if got, err := w.svc.HasRead(ctx, owner, m.Message); err != nil || got != want {
			t.Fatalf("read %q: %v (%v)", m.Body, got, err)
		}
	}
	w.ok(read(owner, message.Read{Seq: last.Seq, Thread: root.ID}))
	if got := talk(); got.Unread != 0 {
		t.Fatalf("after reading it: %+v", got)
	}
	before := w.get(root.ID).Rev
	_, err := w.svc.Edit(ctx, w.tenant, w.who["bot"], w.room, last.ID, message.Edit{Body: "changed"})
	w.ok(err)
	if got := w.get(root.ID); got.Rev <= before {
		t.Fatal("whoever sees the last reply does not hear that it changed")
	}
	w.reply("member", root.ID, "three")
	w.ok(w.svc.ReadActivity(ctx, w.tenant, owner))
	if got := talk(); got.Unread != 0 {
		t.Fatalf("after reading all: %+v", got)
	}
	if err := read(owner, message.Read{Seq: 1, Thread: first.ID}); code(err) != "VALIDATION" {
		t.Fatalf("a reply is not a thread: %v", err)
	}
	if err := read(w.who["outsider"].User, message.Read{Seq: 1, Thread: root.ID}); code(err) != "NOT_FOUND" {
		t.Fatalf("outsider: %v", err)
	}
	if found, err := w.svc.Activity(ctx, w.tenant, w.who["observer"].User, "", query.Pagination{}); err != nil || len(found.Items) != 0 {
		t.Fatalf("of someone who has no part in it: %+v (%v)", found, err)
	}
	page, err := w.svc.List(ctx, w.tenant, w.who["bot"], w.room, message.Range{})
	w.ok(err)
	if page.Items[0].Talk != nil {
		t.Fatal("an agent has no use for it")
	}
}

func TestRetryingAPost(t *testing.T) {
	w := newWorld(t)
	post := func(who string) message.View {
		v, err := w.svc.Post(ctx, w.tenant, w.who[who], w.room, message.Post{Body: "hi", ClientKey: "k"})
		w.ok(err)
		return v
	}
	if a, b := post("member"), post("member"); a.ID != b.ID || len(w.events.Types()) != 1 {
		t.Fatalf("said twice: %+v %+v", a, b)
	}
	if a, b := post("member"), post("bot"); a.ID == b.ID {
		t.Fatal("a key belongs to its author")
	}
}

// TestCatchingUp follows a conversation from a list, by revisions.
func TestCatchingUp(t *testing.T) {
	w := newWorld(t)
	me := w.who["observer"]
	m := w.say("member", "one")
	page, err := w.svc.List(ctx, w.tenant, me, w.room, message.Range{})
	w.ok(err)
	none, err := w.svc.Changes(ctx, w.tenant, me, w.room, page.Rev, 0)
	w.ok(err)
	if len(none.Items) != 0 || none.More || none.Rev != page.Rev {
		t.Fatalf("nothing happened: %+v", none)
	}
	w.reply("owner", m.ID, "re")
	w.say("owner", "two")
	w.ok(w.svc.Delete(ctx, w.tenant, w.who["member"], w.room, m.ID))
	seen, rev := map[identity.MessageID]message.View{}, page.Rev
	for more := true; more; {
		page, err := w.svc.Changes(ctx, w.tenant, me, w.room, rev, 1)
		w.ok(err)
		for _, v := range page.Items {
			seen[v.ID] = v
		}
		rev, more = page.Rev, page.More
	}
	if len(seen) != 3 || seen[m.ID].DeletedAt == nil {
		t.Fatalf("caught up: %+v", seen)
	}
}

func TestUnread(t *testing.T) {
	w := newWorld(t)
	w.svc.WithClock(func() time.Time { return time.Now().Add(time.Minute) }) // after everyone joined
	w.say("member", "hi @owner")
	last := w.say("bot", "hello")
	unread := func(who string) []message.Unread {
		t.Helper()
		got, err := w.svc.Unread(ctx, w.tenant, w.who[who].User)
		w.ok(err)
		return got
	}
	if got := unread("owner"); !reflect.DeepEqual(got, []message.Unread{{Room: w.room, Messages: 2, Mentions: 1}}) {
		t.Fatalf("owner: %+v", got)
	}
	if got := unread("member"); len(got) != 1 || got[0].Messages != 1 {
		t.Fatalf("one's own do not count: %+v", got)
	}
	if got := unread("outsider"); len(got) != 0 {
		t.Fatalf("outsider: %+v", got)
	}
	w.ok(w.svc.MarkRead(ctx, w.tenant, w.who["owner"].User, w.room, message.Read{Seq: last.Seq}))
	if got := unread("owner"); len(got) != 0 {
		t.Fatalf("after reading: %+v", got)
	}
	if err := w.svc.MarkRead(ctx, w.tenant, w.who["outsider"].User, w.room, message.Read{Seq: 1}); code(err) != "NOT_FOUND" {
		t.Fatalf("outsider: %v", err)
	}
	if err := w.svc.MarkRead(ctx, w.tenant, w.who["owner"].User, w.room, message.Read{Seq: -1}); code(err) != "VALIDATION" {
		t.Fatalf("negative: %v", err)
	}
}
