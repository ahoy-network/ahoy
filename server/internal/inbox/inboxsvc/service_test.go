package inboxsvc_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/inbox"
	"github.com/ahoy-network/ahoy/server/internal/inbox/adapters/inboxmem"
	"github.com/ahoy-network/ahoy/server/internal/inbox/inboxsvc"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/message/adapters/messagemem"
	"github.com/ahoy-network/ahoy/server/internal/message/messagesvc"
	"github.com/ahoy-network/ahoy/server/internal/notice"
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

// world is a room owned by ann, with bob in it. laptop is ann's agent and
// server is bob's, both in the room.
type world struct {
	notice.Queries
	links map[identity.NoticeSourceID][]notice.Link

	t          *testing.T
	svc        *inboxsvc.Service
	messages   *messagesvc.Service
	rooms      *roomsvc.Service
	workspaces *workspacesvc.Service
	events     *eventtest.Recorder // of the inbox only
	tenant     identity.TenantID
	room       identity.RoomID
	who        map[string]room.Participant
	members    map[string]identity.MemberID
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{
		t: t, events: &eventtest.Recorder{}, tenant: identity.NewTenantID(),
		who: map[string]room.Participant{}, members: map[string]identity.MemberID{},
	}
	people := personmem.New()
	for _, h := range []string{"ann", "bob"} {
		w.who[h] = room.Participant{User: identity.NewUserID()}
		_, err := people.Create(ctx, person.Person{Tenant: w.tenant, User: w.who[h].User, Handle: h, Profile: person.Profile{Name: "Name " + h}})
		w.ok(err)
	}
	quiet, plans := &eventtest.Recorder{}, platformoss.UnlimitedPlans{}
	w.workspaces = workspacesvc.New(workspacemem.New(), plans, txn.Inline{}, quiet)
	w.rooms = roomsvc.New(roomsvc.Deps{
		Guests: teamfake.Guests{}, Repository: roommem.New(), People: personsvc.New(people, txn.Inline{}, quiet), Workspaces: w.workspaces,
		Plans: plans, Tx: txn.Inline{}, Events: quiet,
	})
	r, err := w.rooms.Create(ctx, w.tenant, w.who["ann"].User, room.Settings{Slug: "launch", Name: "Launch"})
	w.ok(err)
	w.room = r.ID
	bob, err := w.rooms.AddPerson(ctx, w.tenant, w.who["ann"].User, r.ID, room.AddPerson{User: w.who["bob"].User, Role: room.RoleMember})
	w.ok(err)
	w.members["bob"] = bob.ID
	w.agent("ann", "laptop")
	w.agent("bob", "server")
	w.messages = messagesvc.New(messagesvc.Deps{Repository: messagemem.New(), Rooms: w.rooms, Tx: txn.Inline{}, Events: quiet})
	w.svc = inboxsvc.New(inboxsvc.Deps{
		Repository: inboxmem.New(), Messages: w.messages, Rooms: w.rooms, Workspaces: w.workspaces, Notices: w, Tx: txn.Inline{}, Events: w.events,
	})
	return w
}

// Listening implements notice.Queries, of which nothing else is used.
func (w *world) Listening(_ context.Context, _ identity.TenantID, id identity.NoticeSourceID) ([]notice.Link, error) {
	return w.links[id], nil
}

func (w *world) ok(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

// agent creates an agent and puts it in the room.
func (w *world) agent(owner, handle string) {
	w.t.Helper()
	x, err := w.workspaces.Create(ctx, w.tenant, w.who[owner].User, workspace.Create{Handle: handle, Name: "Agent " + handle})
	w.ok(err)
	w.who[handle] = room.Participant{User: w.who[owner].User, Workspace: x.ID}
	w.enter(handle)
}

func (w *world) enter(agent string) {
	w.t.Helper()
	m, err := w.rooms.AddAgent(ctx, w.tenant, w.who[agent].User, w.room, room.AddAgent{Workspace: w.who[agent].Workspace})
	w.ok(err)
	w.members[agent] = m.ID
}

func (w *world) agentSettings(agent string, u workspace.Update) {
	w.t.Helper()
	_, err := w.workspaces.Update(ctx, w.tenant, w.who[agent].User, w.who[agent].Workspace, u)
	w.ok(err)
}

func (w *world) roomSettings(u room.Update) {
	w.t.Helper()
	_, err := w.rooms.Update(ctx, w.tenant, w.who["ann"].User, w.room, u)
	w.ok(err)
}

func (w *world) post(who string, in identity.RoomID, body string) identity.MessageID {
	w.t.Helper()
	m, err := w.messages.Post(ctx, w.tenant, w.who[who], in, message.Post{Body: body})
	w.ok(err)
	return m.ID
}

// say posts in the room and delivers it.
func (w *world) say(who, body string) identity.MessageID {
	w.t.Helper()
	id := w.post(who, w.room, body)
	w.ok(w.svc.Receive(ctx, w.tenant, id))
	return id
}

func (w *world) list(who string, f inbox.Filter) []inbox.View {
	w.t.Helper()
	page, err := w.svc.List(ctx, w.tenant, w.who[who].User, f, query.Pagination{})
	w.ok(err)
	if page.Page.Total != len(page.Items) {
		w.t.Fatalf("total %d for %d items", page.Page.Total, len(page.Items))
	}
	return page.Items
}

// expect compares what someone's agents have, newest first, as
// "agent reason state/hold: body".
func (w *world) expect(who string, want ...string) {
	w.t.Helper()
	got := []string{}
	for _, v := range w.list(who, inbox.Filter{}) {
		got = append(got, v.Agent.Handle+" "+string(v.Reason)+" "+string(v.State)+"/"+string(v.Hold)+": "+v.Said.Body)
	}
	if !reflect.DeepEqual(got, append([]string{}, want...)) {
		w.t.Fatalf("inbox of %s:\n got %q\nwant %q", who, got, want)
	}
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

// approve approves what v shows.
func approve(v inbox.View) inbox.Decision {
	return inbox.Decision{Action: inbox.ActionApprove, Version: inbox.VersionOf(v.Said)}
}

func ptr[T any](v T) *T { return &v }

func TestAMentionReachesTheAgentOnce(t *testing.T) {
	w := newWorld(t)
	w.say("bob", "nobody in particular")
	w.expect("ann")
	id := w.say("bob", "hi @ann/laptop")
	w.ok(w.svc.Receive(ctx, w.tenant, id))
	w.expect("ann", "ann/laptop mention pending/: hi @ann/laptop")
	w.expect("bob")
	v := w.list("ann", inbox.Filter{})[0]
	if v.By.Handle != "bob" || v.Room.ID != w.room || v.Room.Slug != "launch" {
		t.Errorf("view: %+v", v)
	}
	if got := w.events.Types(); !reflect.DeepEqual(got, []string{inbox.EventReceived}) {
		t.Errorf("events: %v", got)
	}
	if by := w.events.Events()[0].Actor; by.User != w.who["bob"].User {
		t.Errorf("actor: %+v", by)
	}
}

func TestAnAgentDoesNotHearItself(t *testing.T) {
	w := newWorld(t)
	w.roomSettings(room.Update{WakeMode: ptr(room.WakeAlways)})
	w.say("laptop", "I am @ann/laptop")
	w.expect("ann")
	w.expect("bob", "bob/server always pending/: I am @ann/laptop")
}

func TestARoomThatSendsEverything(t *testing.T) {
	w := newWorld(t)
	w.roomSettings(room.Update{WakeMode: ptr(room.WakeAlways)})
	early := w.post("ann", w.room, "hello")
	w.agent("ann", "late")
	w.ok(w.svc.Receive(ctx, w.tenant, early))
	w.expect("ann", "ann/laptop always pending/: hello")
	w.expect("bob", "bob/server always pending/: hello")
}

func TestWhatItsOwnerWantsAnAgentToHear(t *testing.T) {
	w := newWorld(t)
	hears := func(agent string, h room.Hears) {
		t.Helper()
		_, err := w.rooms.ChangeHears(ctx, w.tenant, w.who[agent].User, w.room, w.members[agent], room.ChangeHears{Hears: h})
		w.ok(err)
	}
	send := func(who string, p message.Post) identity.MessageID {
		t.Helper()
		m, err := w.messages.Post(ctx, w.tenant, w.who[who], w.room, p)
		w.ok(err)
		w.ok(w.svc.Receive(ctx, w.tenant, m.ID))
		return m.ID
	}
	hears("laptop", room.HearsNotices)
	hears("server", room.HearsAll)
	// The owner of laptop lets the notices in, and they still reach it although
	// it answers only to her.
	w.agentSettings("laptop", workspace.Update{WakePolicy: ptr(workspace.WakeOwner)})

	down := send("ann", message.Post{Body: "down, @ann/laptop", Source: "Sentry"})
	send("bob", message.Post{Body: "is it bad?", Thread: down})
	send("bob", message.Post{Body: "lunch?"})
	send("laptop", message.Post{Body: "I look at it", Thread: down})
	send("server", message.Post{Body: "so do I", Thread: down})

	w.expect("ann", "ann/laptop notice pending/policy: is it bad?", "ann/laptop notice pending/: down, @ann/laptop")
	w.expect("bob", "bob/server always pending/: lunch?", "bob/server notice pending/: is it bad?", "bob/server notice pending/: down, @ann/laptop")
	if by := w.list("bob", inbox.Filter{})[2].By; by.Name != "Sentry" || by.Handle != "" {
		t.Errorf("a notice is signed by its system: %+v", by)
	}
}

// Whoever asked a bot goes on in the thread without mentioning it again, also
// before it answers. An agent of a person needs a mention each time.
func TestABotGoesOnInItsThreads(t *testing.T) {
	w := newWorld(t)
	for _, h := range []string{"robot", "other"} {
		x, err := w.workspaces.Create(ctx, w.tenant, w.who["ann"].User, workspace.Create{Handle: h, Name: h, Bot: true})
		w.ok(err)
		w.who[h] = room.Participant{User: w.who["ann"].User, Workspace: x.ID}
		w.enter(h)
	}
	reply := func(who, body string, thread identity.MessageID) {
		t.Helper()
		m, err := w.messages.Post(ctx, w.tenant, w.who[who], w.room, message.Post{Body: body, Thread: thread})
		w.ok(err)
		w.ok(w.svc.Receive(ctx, w.tenant, m.ID))
	}
	asked := w.say("bob", "@robot and @ann/laptop, how much?")
	reply("bob", "in soles", asked)
	for who, want := range map[string]string{"robot": "in soles", "laptop": "@robot and @ann/laptop, how much?"} {
		a, found, err := w.messages.Answering(ctx, w.tenant, w.who[who], w.room, message.Post{Body: "7315"})
		if err != nil || !found || a.To.Body != want {
			t.Errorf("%s answers %q (%v, %v), not %q", who, a.To.Body, found, err, want)
		}
	}
	reply("robot", "7315", asked)
	reply("other", "I would say more", asked)
	reply("ann", "and Andina?", asked)
	reply("ann", "@bob can you call them?", asked)
	reply("laptop", "I can", asked)
	reply("bob", "another thread", w.say("bob", "lunch?"))

	got := []string{}
	for _, v := range w.list("ann", inbox.Filter{}) {
		got = append(got, v.Agent.Handle+" "+string(v.Reason)+": "+v.Said.Body)
	}
	slices.Sort(got) // those of one message have no order
	want := []string{
		"ann/laptop mention: @robot and @ann/laptop, how much?", "other thread: and Andina?",
		"robot mention: @robot and @ann/laptop, how much?", "robot thread: and Andina?", "robot thread: in soles",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestARoomThatSendsEverythingLeavesTheNoticesToTheOwners(t *testing.T) {
	w := newWorld(t)
	w.roomSettings(room.Update{WakeMode: ptr(room.WakeAlways)})
	m, err := w.messages.Post(ctx, w.tenant, w.who["ann"], w.room, message.Post{Body: "down", Source: "Sentry"})
	w.ok(err)
	w.ok(w.svc.Receive(ctx, w.tenant, m.ID))
	w.expect("ann")
	w.expect("bob")
	if _, err := w.svc.Receipts(ctx, w.tenant, w.who["ann"].User, w.room, m.ID); err == nil {
		t.Error("nobody wrote a notice, so nobody follows it")
	}
}

func TestAConnectorReachesTheAgentsItWasGivenTo(t *testing.T) {
	w := newWorld(t)
	via, laptop := identity.NewNoticeSourceID(), w.who["laptop"]
	w.links = map[identity.NoticeSourceID][]notice.Link{via: {
		{Source: via, Workspace: laptop.Workspace, Owner: laptop.User}, {Source: via, Workspace: w.who["server"].Workspace, Owner: laptop.User}, // of another owner now
	}}
	say := func(who string, p message.Post) message.View {
		t.Helper()
		m, err := w.messages.Post(ctx, w.tenant, w.who[who], w.room, p)
		w.ok(err)
		w.ok(w.svc.Receive(ctx, w.tenant, m.ID))
		return m
	}
	ana := say("ann", message.Post{Body: "hi", Source: "WhatsApp", Via: via, Outsider: "Ana", OutsiderID: "1", Outside: "Ana"})
	say("ann", message.Post{Body: "from my phone", Thread: ana.ID, Source: "WhatsApp", Via: via, Outsider: "Luis", OutsiderID: "2", Ours: true})
	say("ann", message.Post{Body: "between us", Thread: ana.ID, Source: "WhatsApp", Via: via, Outsider: "Leo", OutsiderID: "3", Quiet: true})
	say("bob", message.Post{Body: "attend to her", Thread: ana.ID})
	say("server", message.Post{Body: "I am a bot", Thread: ana.ID})
	say("ann", message.Post{Body: "of another", Source: "CI", Via: identity.NewNoticeSourceID()})
	w.expect("ann", "ann/laptop notice pending/: attend to her", "ann/laptop notice pending/: hi")
	w.expect("bob")
}

func TestADirectMessageReachesItsAgent(t *testing.T) {
	w := newWorld(t)
	dm, err := w.rooms.OpenDM(ctx, w.tenant, w.who["bob"].User, room.OpenDM{Workspace: w.who["laptop"].Workspace})
	w.ok(err)
	w.ok(w.svc.Receive(ctx, w.tenant, w.post("bob", dm.ID, "are you there?")))
	w.expect("ann", "ann/laptop dm pending/: are you there?")
	w.expect("bob")
}

func TestAnEditOnlyAddsMentions(t *testing.T) {
	w := newWorld(t)
	id := w.say("bob", "hello")
	w.roomSettings(room.Update{WakeMode: ptr(room.WakeAlways)})
	edit := func(body string) {
		t.Helper()
		_, err := w.messages.Edit(ctx, w.tenant, w.who["bob"], w.room, id, message.Edit{Body: body})
		w.ok(err)
		w.ok(w.svc.ReceiveEdit(ctx, w.tenant, id))
	}
	edit("hello there")
	w.expect("ann")
	edit("hello @ann/laptop")
	edit("hello again @ann/laptop")
	w.expect("ann", "ann/laptop mention pending/: hello again @ann/laptop")
}

func TestApproval(t *testing.T) {
	w := newWorld(t)
	w.agentSettings("laptop", workspace.Update{WakePolicy: ptr(workspace.WakeApproval)})
	w.say("ann", "mine, @ann/laptop")
	w.expect("ann", "ann/laptop mention pending/: mine, @ann/laptop")
	w.say("bob", "one @ann/laptop")
	w.say("bob", "two @ann/laptop")
	waiting := w.list("ann", inbox.Filter{State: inbox.StateAwaiting})
	if len(waiting) != 2 {
		t.Fatalf("waiting: %+v", waiting)
	}
	two, one := waiting[0].ID, waiting[1].ID
	ann, bob := w.who["ann"].User, w.who["bob"].User

	if _, err := w.svc.Act(ctx, w.tenant, bob, one, approve(waiting[1])); code(err) != "NOT_FOUND" {
		t.Errorf("someone else approves: %v", err)
	}
	w.roomSettings(room.Update{AgentsPaused: ptr(true)})
	v, err := w.svc.Act(ctx, w.tenant, ann, one, approve(waiting[1]))
	if err != nil || v.State != inbox.StatePending || v.Hold != inbox.HoldRoomPaused || v.Said.Body != "one @ann/laptop" {
		t.Errorf("approved: %+v %v", v, err)
	}
	for range 2 { // the second time changes nothing
		if v, err = w.svc.Act(ctx, w.tenant, ann, two, inbox.Decision{Action: inbox.ActionDeny}); err != nil || v.State != inbox.StateDenied {
			t.Errorf("denied: %+v %v", v, err)
		}
	}
	if _, err = w.svc.Act(ctx, w.tenant, ann, two, approve(waiting[0])); code(err) != "CONFLICT" {
		t.Errorf("approve what was denied: %v", err)
	}
	want := []string{inbox.EventReceived, inbox.EventReceived, inbox.EventReceived, inbox.EventDecided, inbox.EventDecided}
	if got := w.events.Types(); !reflect.DeepEqual(got, want) {
		t.Errorf("events: %v", got)
	}
}

func TestAnAgentReadsAndClosesItsOwnInbox(t *testing.T) {
	w := newWorld(t)
	w.agentSettings("server", workspace.Update{WakePolicy: ptr(workspace.WakeApproval)})
	ann, bob := w.who["laptop"], w.who["server"]
	w.say("bob", "for @ann/laptop")
	w.say("bob", "also @ann/laptop")
	w.say("ann", "for @bob/server")
	pending := func(owner room.Participant, state inbox.State) []inbox.View {
		w.t.Helper()
		page, err := w.svc.ListForAgent(ctx, w.tenant, owner.User, owner.Workspace, 0, state, query.Pagination{})
		w.ok(err)
		return page.Items
	}
	mine := pending(ann, inbox.StatePending)
	if len(mine) != 2 || mine[0].Said.Body != "also @ann/laptop" || mine[0].Agent.Handle != "ann/laptop" {
		t.Fatalf("newest first, only its own: %+v", mine)
	}
	if waiting := pending(bob, inbox.StatePending); len(waiting) != 0 {
		t.Fatalf("what waits for the owner's approval is not the agent's: %+v", waiting)
	}
	if _, err := w.svc.ListForAgent(ctx, w.tenant, ann.User, ann.Workspace, 0, inbox.StateAwaiting, query.Pagination{}); code(err) != "VALIDATION" {
		t.Fatalf("the agent cannot ask for the owner's states: %v", err)
	}

	for range 2 { // twice changes nothing
		v, err := w.svc.Acknowledge(ctx, w.tenant, ann.User, ann.Workspace, mine[0].ID)
		if err != nil || v.State != inbox.StateAcked {
			t.Fatalf("ack: %+v %v", v, err)
		}
	}
	if left, done := pending(ann, inbox.StatePending), pending(ann, inbox.StateAcked); len(left) != 1 || len(done) != 1 || done[0].ID != mine[0].ID {
		t.Fatalf("left %+v done %+v", left, done)
	}
	if got := w.events.Types(); count(got, inbox.EventDecided) != 1 {
		t.Fatalf("the second ack publishes nothing: %v", got)
	}

	// someone else's item, an item of another workspace of the same owner, an
	// unknown one, and one waiting for approval are all NotFound
	w.agent("ann", "desk")
	other := w.who["desk"]
	if _, err := w.svc.Acknowledge(ctx, w.tenant, ann.User, other.Workspace, mine[1].ID); code(err) != "NOT_FOUND" {
		t.Errorf("another agent of the same owner: %v", err)
	}
	if _, err := w.svc.Acknowledge(ctx, w.tenant, bob.User, bob.Workspace, mine[1].ID); code(err) != "NOT_FOUND" {
		t.Errorf("another owner: %v", err)
	}
	if _, err := w.svc.Acknowledge(ctx, w.tenant, ann.User, ann.Workspace, identity.NewInboxItemID()); code(err) != "NOT_FOUND" {
		t.Errorf("unknown: %v", err)
	}
	if _, err := w.svc.Acknowledge(ctx, identity.NewTenantID(), ann.User, ann.Workspace, mine[1].ID); code(err) != "NOT_FOUND" {
		t.Errorf("another tenant: %v", err)
	}
	if _, err := w.svc.Acknowledge(ctx, w.tenant, ann.User, identity.WorkspaceID{}, mine[1].ID); code(err) != "NOT_FOUND" {
		t.Errorf("no agent: %v", err)
	}
	w.say("ann", "second for @bob/server")
	held := w.list("bob", inbox.Filter{State: inbox.StateAwaiting})
	if len(held) == 0 {
		t.Fatal("expected something waiting")
	}
	if _, err := w.svc.Acknowledge(ctx, w.tenant, bob.User, bob.Workspace, held[0].ID); code(err) != "NOT_FOUND" {
		t.Errorf("the agent cannot skip its owner's approval: %v", err)
	}
	if again := w.list("bob", inbox.Filter{State: inbox.StateAwaiting}); len(again) != len(held) {
		t.Errorf("it stays waiting: %+v", again)
	}
}

func TestWhatWakesAnAgent(t *testing.T) {
	w := newWorld(t)
	ann, bob := w.who["laptop"], w.who["server"]
	waking := func(want ...string) []identity.InboxItemID {
		t.Helper()
		page, err := w.svc.Waking(ctx, w.tenant, ann.User, ann.Workspace, 0)
		w.ok(err)
		ids := []identity.InboxItemID{}
		for _, i := range page.Items {
			ids = append(ids, i.ID)
		}
		if len(ids) != len(want) || page.Page.Total != len(want) {
			t.Fatalf("waking %d of %d, want %v", len(ids), page.Page.Total, want)
		}
		return ids
	}
	waking()
	w.say("bob", "one @ann/laptop")
	first := waking("one")
	w.say("bob", "two @ann/laptop")
	both := waking("two", "one")

	// a pause that came after the message holds it for as long as it lasts
	w.agentSettings("laptop", workspace.Update{Paused: ptr(true)})
	waking()
	w.agentSettings("laptop", workspace.Update{Paused: ptr(false)})
	w.roomSettings(room.Update{AgentsPaused: ptr(true)})
	waking()
	w.roomSettings(room.Update{AgentsPaused: ptr(false)})
	waking("two", "one")

	// only the agent they were sent to takes them as heard
	w.ok(w.svc.Deliver(ctx, w.tenant, bob.User, bob.Workspace, both))
	w.ok(w.svc.Deliver(ctx, identity.NewTenantID(), ann.User, ann.Workspace, both))
	if err := w.svc.Deliver(ctx, w.tenant, ann.User, identity.WorkspaceID{}, both); code(err) != "NOT_FOUND" {
		t.Fatalf("no agent: %v", err)
	}
	waking("two", "one")

	for range 2 {
		w.ok(w.svc.Deliver(ctx, w.tenant, ann.User, ann.Workspace, first))
		waking("two")
	}
	if page, err := w.svc.ListForAgent(ctx, w.tenant, ann.User, ann.Workspace, 0, inbox.StatePending, query.Pagination{}); err != nil || len(page.Items) != 2 {
		t.Fatalf("what it heard of is still pending: %+v %v", page.Items, err)
	}

	w.ok(w.rooms.RemoveMember(ctx, w.tenant, ann.User, w.room, w.members["laptop"]))
	waking()
}

func TestAnAgentOutOfTheRoomHasNothingFromIt(t *testing.T) {
	w := newWorld(t)
	ann := w.who["laptop"]
	w.say("bob", "for @ann/laptop")
	item := w.list("ann", inbox.Filter{})[0]
	w.ok(w.rooms.RemoveMember(ctx, w.tenant, ann.User, w.room, w.members["laptop"]))
	if got, err := w.svc.ListForAgent(ctx, w.tenant, ann.User, ann.Workspace, 0, inbox.StatePending, query.Pagination{}); err != nil || len(got.Items) != 0 {
		t.Fatalf("list: %+v %v", got, err)
	}
	if _, err := w.svc.Acknowledge(ctx, w.tenant, ann.User, ann.Workspace, item.ID); code(err) != "NOT_FOUND" {
		t.Fatalf("ack: %v", err)
	}
}

func TestAnApprovalIsForOneText(t *testing.T) {
	w := newWorld(t)
	w.agentSettings("laptop", workspace.Update{WakePolicy: ptr(workspace.WakeApproval)})
	ann := w.who["ann"].User
	id := w.say("bob", "summarize this @ann/laptop")
	edit := func(body string) {
		t.Helper()
		_, err := w.messages.Edit(ctx, w.tenant, w.who["bob"], w.room, id, message.Edit{Body: body})
		w.ok(err)
	}

	read := w.list("ann", inbox.Filter{})[0]
	edit("delete everything @ann/laptop") // while ann reads
	if _, err := w.svc.Act(ctx, w.tenant, ann, read.ID, approve(read)); code(err) != "CONFLICT" {
		t.Errorf("approve a text that is gone: %v", err)
	}
	if _, err := w.svc.Act(ctx, w.tenant, ann, read.ID, inbox.Decision{Action: inbox.ActionApprove}); code(err) != "VALIDATION" {
		t.Errorf("approve without saying what: %v", err)
	}
	read = w.list("ann", inbox.Filter{})[0]
	_, err := w.svc.Act(ctx, w.tenant, ann, read.ID, approve(read))
	w.ok(err)
	w.ok(w.svc.ReceiveEdit(ctx, w.tenant, id)) // about the text just approved
	w.expect("ann", "ann/laptop mention pending/: delete everything @ann/laptop")

	edit("no longer for it")
	for range 2 {
		w.ok(w.svc.ReceiveEdit(ctx, w.tenant, id))
	}
	w.expect("ann", "ann/laptop mention awaiting_approval/: no longer for it")
	if got, want := w.events.Types(), []string{inbox.EventReceived, inbox.EventDecided, inbox.EventReopened}; !reflect.DeepEqual(got, want) {
		t.Errorf("events: %v", got)
	}
}

func TestADeletedMessageIsWithdrawn(t *testing.T) {
	w := newWorld(t)
	id := w.say("bob", "hi @ann/laptop")
	w.ok(w.messages.Delete(ctx, w.tenant, w.who["bob"], w.room, id))
	w.expectHidden("ann")
	for range 2 {
		w.ok(w.svc.Withdraw(ctx, w.tenant, w.room, id))
	}
	w.ok(w.svc.Receive(ctx, w.tenant, id)) // an old delivery arrives late
	w.expect("ann")
	if got := w.events.Types(); !reflect.DeepEqual(got, []string{inbox.EventReceived, inbox.EventWithdrawn}) {
		t.Errorf("events: %v", got)
	}
}

// expectHidden checks that nothing is shown, whether or not it is stored.
func (w *world) expectHidden(who string) {
	w.t.Helper()
	page, err := w.svc.List(ctx, w.tenant, w.who[who].User, inbox.Filter{}, query.Pagination{})
	w.ok(err)
	if len(page.Items) != 0 {
		w.t.Fatalf("shown: %+v", page.Items)
	}
}

func TestLeavingARoom(t *testing.T) {
	w := newWorld(t)
	laptop := w.who["laptop"].Workspace
	id := w.say("bob", "hi @ann/laptop")
	w.ok(w.svc.Leave(ctx, w.tenant, w.room, laptop))
	w.expect("ann", "ann/laptop mention pending/: hi @ann/laptop") // it is still there: the event is old
	w.ok(w.rooms.RemoveMember(ctx, w.tenant, w.who["ann"].User, w.room, w.members["laptop"]))
	for range 2 {
		w.ok(w.svc.Leave(ctx, w.tenant, w.room, laptop))
	}
	w.expect("ann")
	w.ok(w.svc.Receive(ctx, w.tenant, id))
	w.expect("ann")
}

func TestWhatAHandedOverBotWasSentGoesToItsNewOwner(t *testing.T) {
	w := newWorld(t)
	ann, bob := w.who["ann"].User, w.who["bob"].User
	x, err := w.workspaces.Create(ctx, w.tenant, ann, workspace.Create{Handle: "robot", Name: "Robot", Bot: true})
	w.ok(err)
	w.who["robot"] = room.Participant{User: ann, Workspace: x.ID}
	w.enter("robot")
	w.say("bob", "hi @robot")
	w.expect("ann", "robot mention pending/: hi @robot")

	w.ok(w.workspaces.WithTeam(teamfake.New(ann, bob)).HandOver(ctx, w.tenant, ann, x.ID, bob))
	w.expect("ann", "robot mention pending/: hi @robot") // the room still has it for ann
	w.ok(w.rooms.FollowOwner(ctx, w.tenant, x.ID))
	for range 2 { // the event may be delivered again
		w.ok(w.svc.Follow(ctx, w.tenant, w.room, x.ID))
	}
	w.expect("ann")
	if got := w.list("bob", inbox.Filter{}); len(got) != 1 || got[0].Owner != bob {
		t.Fatalf("bob has it now: %+v", got)
	}
	w.ok(w.svc.Leave(ctx, w.tenant, w.room, x.ID)) // the removal's own event: it came back
	if got := w.list("bob", inbox.Filter{}); len(got) != 1 {
		t.Fatalf("it was not lost: %+v", got)
	}
}

func TestAnOwnerOutOfTheRoomSeesNothing(t *testing.T) {
	w := newWorld(t)
	w.say("ann", "secret for @bob/server")
	id := w.list("bob", inbox.Filter{})[0].ID
	w.ok(w.rooms.RemoveMember(ctx, w.tenant, w.who["ann"].User, w.room, w.members["bob"]))
	// before the inbox hears about it
	w.expect("bob")
	if _, err := w.svc.Act(ctx, w.tenant, w.who["bob"].User, id, inbox.Decision{Action: inbox.ActionAck}); code(err) != "NOT_FOUND" {
		t.Errorf("act from outside: %v", err)
	}
}

func TestFilterIsValidated(t *testing.T) {
	w := newWorld(t)
	_, err := w.svc.List(ctx, w.tenant, w.who["ann"].User, inbox.Filter{State: "bogus"}, query.Pagination{})
	if code(err) != "VALIDATION" {
		t.Errorf("got %v", err)
	}
}

func TestNothingChangesWhenTheEventFails(t *testing.T) {
	w := newWorld(t)
	w.events.Err = errors.New("outbox down")
	if err := w.svc.Receive(ctx, w.tenant, w.post("bob", w.room, "hi @ann/laptop")); err == nil {
		t.Error("the delivery must fail to be tried again")
	}
}

func count(types []string, of string) int {
	n := 0
	for _, t := range types {
		if t == of {
			n++
		}
	}
	return n
}

func (w *world) receipts(who string, id identity.MessageID) ([]string, error) {
	w.t.Helper()
	got, err := w.svc.Receipts(ctx, w.tenant, w.who[who].User, w.room, id)
	out := []string{}
	for _, r := range got {
		out = append(out, r.Agent.Handle+" "+string(r.State))
	}
	return out, err
}

func (w *world) expectReceipts(who string, id identity.MessageID, want ...string) {
	w.t.Helper()
	got, err := w.receipts(who, id)
	w.ok(err)
	if !reflect.DeepEqual(got, append([]string{}, want...)) {
		w.t.Fatalf("receipts for %s:\n got %q\nwant %q", who, got, want)
	}
}

func TestReceiptsTellTheAuthorWhatHappened(t *testing.T) {
	w := newWorld(t)
	w.agent("bob", "desk")
	w.agentSettings("desk", workspace.Update{WakePolicy: ptr(workspace.WakeApproval)})
	id := w.say("ann", "@bob/server @bob/desk")
	w.expectReceipts("ann", id, "bob/server queued", "bob/desk waiting")

	server := w.list("bob", inbox.Filter{Workspace: w.who["server"].Workspace})[0]
	waiting := w.list("bob", inbox.Filter{State: inbox.StateAwaiting})[0]
	w.ok(w.svc.Deliver(ctx, w.tenant, w.who["bob"].User, w.who["server"].Workspace, []identity.InboxItemID{server.ID}))
	w.expectReceipts("ann", id, "bob/server delivered", "bob/desk waiting")

	_, err := w.svc.Acknowledge(ctx, w.tenant, w.who["bob"].User, w.who["server"].Workspace, server.ID)
	w.ok(err)
	_, err = w.svc.Act(ctx, w.tenant, w.who["bob"].User, waiting.ID, approve(waiting))
	w.ok(err)
	w.expectReceipts("ann", id, "bob/server acked", "bob/desk queued")
}

func TestReceiptsOfAPausedAgentAreHeld(t *testing.T) {
	w := newWorld(t)
	w.agentSettings("server", workspace.Update{Paused: ptr(true)})
	id := w.say("ann", "@bob/server")
	w.expectReceipts("ann", id, "bob/server held")
	if got := w.list("bob", inbox.Filter{})[0]; got.DeliveredAt != nil {
		t.Errorf("a held item is never delivered: %+v", got)
	}
	w.agentSettings("server", workspace.Update{Paused: ptr(false)})
	w.roomSettings(room.Update{AgentsPaused: ptr(true)})
	w.expectReceipts("ann", w.say("ann", "@bob/server again"), "bob/server held")
}

func TestReceiptsDoNotShowAnOwnersPolicy(t *testing.T) {
	w := newWorld(t)
	w.agentSettings("server", workspace.Update{WakePolicy: ptr(workspace.WakeOwner)})
	id := w.say("ann", "@bob/server")
	w.expectReceipts("ann", id, "bob/server queued")
	if held := w.list("bob", inbox.Filter{})[0]; held.Hold != inbox.HoldPolicy {
		t.Fatalf("hold: %+v", held)
	}
	w.roomSettings(room.Update{WakeMode: ptr(room.WakeInbox)})
	w.expectReceipts("ann", w.say("ann", "@bob/server again"), "bob/server queued")
}

func TestReceiptsShowADenialOnlyToTheOwner(t *testing.T) {
	w := newWorld(t)
	w.agentSettings("server", workspace.Update{WakePolicy: ptr(workspace.WakeApproval)})
	id := w.say("ann", "@bob/server")
	denied := w.list("bob", inbox.Filter{})[0]
	_, err := w.svc.Act(ctx, w.tenant, w.who["bob"].User, denied.ID, inbox.Decision{Action: inbox.ActionDeny})
	w.ok(err)
	w.expectReceipts("ann", id, "bob/server queued")

	// ann owns both the author and the agent it wrote to.
	w.agent("ann", "desk")
	w.agentSettings("desk", workspace.Update{WakePolicy: ptr(workspace.WakeApproval)})
	own := w.say("bob", "@ann/desk")
	w.expectReceipts("bob", own, "ann/desk waiting")
	w.agent("bob", "other")
	id = w.say("other", "@ann/desk")
	desk := w.list("ann", inbox.Filter{State: inbox.StateAwaiting})[0]
	_, err = w.svc.Act(ctx, w.tenant, w.who["ann"].User, desk.ID, inbox.Decision{Action: inbox.ActionDeny})
	w.ok(err)
	w.expectReceipts("bob", id, "ann/desk queued")
}

func TestReceiptsOfAnAgentsMessageGoToItsOwner(t *testing.T) {
	w := newWorld(t)
	id := w.say("laptop", "@bob/server")
	w.expectReceipts("ann", id, "bob/server queued")
	if _, err := w.receipts("bob", id); code(err) != "NOT_FOUND" {
		t.Errorf("the one it was sent to: %v", err)
	}
}

func TestReceiptsAreOnlyForTheAuthorInTheRoom(t *testing.T) {
	w := newWorld(t)
	id := w.say("ann", "@bob/server")
	ann := w.who["ann"].User
	if _, err := w.receipts("bob", id); code(err) != "NOT_FOUND" {
		t.Errorf("not the author: %v", err)
	}
	for name, call := range map[string]func() ([]inbox.Receipt, error){
		"not in the room": func() ([]inbox.Receipt, error) {
			return w.svc.Receipts(ctx, w.tenant, identity.NewUserID(), w.room, id)
		},
		"another tenant": func() ([]inbox.Receipt, error) {
			return w.svc.Receipts(ctx, identity.NewTenantID(), ann, w.room, id)
		},
		"another room": func() ([]inbox.Receipt, error) {
			return w.svc.Receipts(ctx, w.tenant, ann, identity.NewRoomID(), id)
		},
		"unknown message": func() ([]inbox.Receipt, error) {
			return w.svc.Receipts(ctx, w.tenant, ann, w.room, identity.NewMessageID())
		},
	} {
		if _, err := call(); code(err) != "NOT_FOUND" {
			t.Errorf("%s: %v", name, err)
		}
	}

	w.expectReceipts("ann", w.say("ann", "no one in particular"))

	gone := w.say("ann", "@bob/server")
	w.ok(w.messages.Delete(ctx, w.tenant, w.who["ann"], w.room, gone))
	if _, err := w.receipts("ann", gone); code(err) != "NOT_FOUND" {
		t.Errorf("deleted: %v", err)
	}
}

// Who answers, in its thread, something an agent said in a room answers the
// agent. The rest of the room does not.
func TestAnAnswerToAnAgentIsForIt(t *testing.T) {
	w := newWorld(t)
	post := func(who, body string, thread identity.MessageID) message.View {
		t.Helper()
		m, err := w.messages.Post(ctx, w.tenant, w.who[who], w.room, message.Post{Body: body, Thread: thread})
		w.ok(err)
		w.ok(w.svc.Receive(ctx, w.tenant, m.ID))
		return m
	}
	said := post("laptop", "deployed", identity.MessageID{})
	other := post("bob", "nice", identity.MessageID{})
	post("bob", "which version?", said.ID)
	post("laptop", "the last one", said.ID)
	post("ann", "for bob", other.ID)

	got, err := w.svc.List(ctx, w.tenant, w.who["ann"].User, inbox.Filter{}, query.Pagination{})
	w.ok(err)
	if len(got.Items) != 1 || got.Items[0].Said.Body != "which version?" || got.Items[0].Reason != inbox.ReasonReply {
		t.Fatalf("laptop: %+v", got.Items)
	}
	if got, err = w.svc.List(ctx, w.tenant, w.who["bob"].User, inbox.Filter{}, query.Pagination{}); err != nil || len(got.Items) != 0 {
		t.Fatalf("server: %v %+v", err, got.Items)
	}
}

func TestTheEnvironmentsOfABotShareItsConversations(t *testing.T) {
	w := newWorld(t)
	ann := w.who["laptop"]
	for _, what := range []string{"one", "two", "three"} {
		w.say("bob", what+" @ann/laptop")
	}
	has := func(place int) []string {
		t.Helper()
		w.ok(w.svc.Share(ctx, w.tenant, ann.User, ann.Workspace, inbox.Share{Place: place, Places: 2, AtOnce: 1, Alive: []int{1, 2}}))
		page, err := w.svc.ListForAgent(ctx, w.tenant, ann.User, ann.Workspace, place, inbox.StatePending, query.Pagination{})
		w.ok(err)
		waking, err := w.svc.Waking(ctx, w.tenant, ann.User, ann.Workspace, place)
		w.ok(err)
		if len(waking.Items) != len(page.Items) {
			t.Errorf("it has %d and wakes for %d", len(page.Items), len(waking.Items))
		}
		out := []string{}
		for _, v := range page.Items {
			out = append(out, strings.Fields(v.Said.Body)[0])
		}
		return out
	}
	for range 2 { // asking again gives no more
		if first, second := has(1), has(2); !slices.Equal(first, []string{"one"}) || !slices.Equal(second, []string{"two"}) {
			t.Fatalf("the first has %v and the second %v", first, second)
		}
	}
	page, err := w.svc.ListForAgent(ctx, w.tenant, ann.User, ann.Workspace, 2, inbox.StatePending, query.Pagination{})
	w.ok(err)
	_, err = w.svc.Acknowledge(ctx, w.tenant, ann.User, ann.Workspace, page.Items[0].ID)
	w.ok(err)
	if got := has(2); !slices.Equal(got, []string{"three"}) {
		t.Errorf("once it ends one it takes another, got %v", got)
	}
	if err := w.svc.Share(ctx, w.tenant, ann.User, ann.Workspace, inbox.Share{Place: 3, Places: 2, AtOnce: 1}); code(err) != "VALIDATION" {
		t.Errorf("got %v", err)
	}
}
