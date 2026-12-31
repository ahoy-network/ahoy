package pushsvc_test

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/draft"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/inbox"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/message/adapters/messagemem"
	"github.com/ahoy-network/ahoy/server/internal/message/messagesvc"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/person/adapters/personmem"
	"github.com/ahoy-network/ahoy/server/internal/person/personsvc"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/push"
	"github.com/ahoy-network/ahoy/server/internal/push/adapters/pushmem"
	"github.com/ahoy-network/ahoy/server/internal/push/pushsvc"
	"github.com/ahoy-network/ahoy/server/internal/push/pushtest"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/room/adapters/roommem"
	"github.com/ahoy-network/ahoy/server/internal/room/roomsvc"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teamfake"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacemem"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacesvc"
)

var ctx = context.Background()

type places struct {
	team.Places
	team team.Team
	away map[identity.UserID]bool
}

func (p *places) Mine(_ context.Context, user identity.UserID) ([]team.Team, error) {
	if p.away[user] {
		return nil, nil
	}
	return []team.Team{p.team}, nil
}

func (p *places) Recent(_ context.Context, _ identity.TenantID, user identity.UserID) (team.Standing, error) {
	return team.Standing{Active: !p.away[user], Permissions: []permission.Permission{permission.RoomRead}}, nil
}

type pending struct{ broken bool }

func (p *pending) Pending(context.Context, identity.UserID) (int, error) {
	if p.broken {
		return 0, errors.New("a team does not answer")
	}
	return 7, nil
}

// waiting is what waits for ann.
type drafts struct {
	draft.Queries
	items []draft.View
}

func (d *drafts) List(context.Context, identity.TenantID, identity.UserID, query.Pagination) (query.Paginated[draft.View], error) {
	return query.Paginated[draft.View]{Items: d.items}, nil
}

type inboxes struct {
	inbox.Queries
	items []inbox.View
}

func (i *inboxes) List(_ context.Context, _ identity.TenantID, _ identity.UserID, f inbox.Filter, _ query.Pagination) (query.Paginated[inbox.View], error) {
	out := query.Paginated[inbox.View]{}
	for _, x := range i.items {
		if x.State == f.State && slices.Contains(f.Items, x.ID) {
			out.Items = append(out.Items, x)
		}
	}
	return out, nil
}

type contexts struct {
	contextdoc.Queries
	items []contextdoc.ProposalView
}

func (c *contexts) Proposals(context.Context, contextdoc.Doc, room.Participant, contextdoc.ProposalFilter, query.Pagination) (query.Paginated[contextdoc.ProposalView], error) {
	return query.Paginated[contextdoc.ProposalView]{Items: c.items}, nil
}

// world is the channel #launch of ann, with bob and carol. laptop is an agent
// of bob, helper one of ann, and robot a bot of ann. Everyone has a phone.
type world struct {
	pending    pending
	t          *testing.T
	svc        *pushsvc.Service
	rooms      *roomsvc.Service
	messages   *messagesvc.Service
	workspaces *workspacesvc.Service
	repo       *pushmem.Repository
	places     *places
	sender     *pushtest.Sender
	events     *eventtest.Recorder
	drafts     *drafts
	inboxes    *inboxes
	contexts   *contexts
	now        time.Time
	tenant     identity.TenantID
	launch     identity.RoomID
	who        map[string]room.Participant
	phones     map[string]push.Device
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{
		t: t, repo: pushmem.New(), sender: &pushtest.Sender{}, events: &eventtest.Recorder{}, drafts: &drafts{}, inboxes: &inboxes{}, contexts: &contexts{},
		now: time.Now().UTC(), tenant: identity.NewTenantID(), who: map[string]room.Participant{}, phones: map[string]push.Device{},
	}
	w.places = &places{team: team.Team{Tenant: w.tenant, Slug: "acme", Name: "Acme"}, away: map[identity.UserID]bool{}}
	people, quiet, plans := personmem.New(), &eventtest.Recorder{}, platformoss.UnlimitedPlans{}
	for _, h := range []string{"ann", "bob", "carol"} {
		w.who[h] = room.Participant{User: identity.NewUserID()}
		_, err := people.Create(ctx, person.Person{Tenant: w.tenant, User: w.who[h].User, Handle: h, Profile: person.Profile{Name: strings.ToUpper(h[:1]) + h[1:]}})
		w.ok(err)
	}
	w.workspaces = workspacesvc.New(workspacemem.New(), plans, txn.Inline{}, quiet)
	w.rooms = roomsvc.New(roomsvc.Deps{
		Repository: roommem.New(), People: personsvc.New(people, txn.Inline{}, quiet), Workspaces: w.workspaces,
		Plans: plans, Guests: teamfake.Guests{}, Tx: txn.Inline{}, Events: quiet,
	})
	r, err := w.rooms.Create(ctx, w.tenant, w.who["ann"].User, room.Settings{Slug: "launch", Name: "Launch"})
	w.ok(err)
	w.launch = r.ID
	for _, h := range []string{"bob", "carol"} {
		_, err := w.rooms.AddPerson(ctx, w.tenant, w.who["ann"].User, r.ID, room.AddPerson{User: w.who[h].User, Role: room.RoleMember})
		w.ok(err)
	}
	for _, a := range []struct {
		handle, owner string
		bot           bool
	}{{"laptop", "bob", false}, {"helper", "ann", false}, {"robot", "ann", true}} {
		owner := w.who[a.owner].User
		x, err := w.workspaces.Create(ctx, w.tenant, owner, workspace.Create{Handle: a.handle, Name: strings.ToUpper(a.handle[:1]) + a.handle[1:], Bot: a.bot})
		w.ok(err)
		_, err = w.rooms.AddAgent(ctx, w.tenant, owner, r.ID, room.AddAgent{Workspace: x.ID})
		w.ok(err)
		w.who[a.handle] = room.Participant{User: owner, Workspace: x.ID}
	}
	w.messages = messagesvc.New(messagesvc.Deps{Repository: messagemem.New(), Rooms: w.rooms, Tx: txn.Inline{}, Events: quiet})
	w.svc = pushsvc.New(pushsvc.Deps{
		Repository: w.repo, Finder: w.repo, Sender: w.sender, Rooms: w.rooms, Messages: w.messages, Drafts: w.drafts, Inboxes: w.inboxes,
		Contexts: w.contexts, Places: w.places, Pending: &w.pending, Tx: txn.Inline{}, Events: w.events, PublicURL: "https://ahoy.test",
		Log: slog.New(slog.DiscardHandler),
	}).WithClock(func() time.Time { return w.now })
	for _, h := range []string{"ann", "bob", "carol"} {
		w.phones[h] = w.register(h, h)
	}
	return w
}

func (w *world) ok(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) register(who, address string) push.Device {
	w.t.Helper()
	d, err := w.svc.Register(ctx, w.tenant, w.who[who].User, identity.NewSessionID(), push.Register{Name: who + "'s phone", Address: pushtest.Address(address)})
	w.ok(err)
	return d
}

func (w *world) dm(from, to string) identity.RoomID {
	w.t.Helper()
	input := room.OpenDM{User: w.who[to].User}
	if x := w.who[to].Workspace; !x.IsZero() {
		input = room.OpenDM{Workspace: x}
	}
	if !w.who[from].Workspace.IsZero() {
		r, err := w.rooms.OpenDMAsAgent(ctx, w.tenant, w.who[from], input)
		w.ok(err)
		return r.ID
	}
	r, err := w.rooms.OpenDM(ctx, w.tenant, w.who[from].User, input)
	w.ok(err)
	return r.ID
}

func (w *world) say(who string, in identity.RoomID, post message.Post) message.View {
	w.t.Helper()
	m, err := w.messages.Post(ctx, w.tenant, w.who[who], in, post)
	w.ok(err)
	w.ok(w.svc.Said(ctx, w.tenant, m.ID))
	return m
}

// told lets the wait pass and returns who was told what: "ann: Bob wrote to you".
func (w *world) told() []string {
	w.t.Helper()
	w.now = w.now.Add(push.Wait)
	_, err := w.svc.SendDue(ctx)
	w.ok(err)
	return w.sent()
}

func (w *world) sent() []string {
	out := []string{}
	for _, s := range w.sender.Take() {
		out = append(out, strings.TrimPrefix(s.To.Endpoint, "https://web.push.apple.com/")+": "+s.Text.Title)
	}
	slices.Sort(out)
	return out
}

func (w *world) want(what string, want ...string) {
	w.t.Helper()
	if got := w.told(); !slices.Equal(got, want) && len(got)+len(want) > 0 {
		w.t.Errorf("%s: told %q, want %q", what, got, want)
	}
}

func TestWhoIsTold(t *testing.T) {
	w := newWorld(t)
	w.say("bob", w.dm("bob", "ann"), message.Post{Body: "hi"})
	w.want("a direct message", "ann: Bob wrote to you")
	w.say("bob", w.launch, message.Post{Body: "hi all"})
	w.want("what is for nobody in particular")
	w.say("bob", w.launch, message.Post{Body: "@ann and @bob look, @helper too"})
	w.want("a mention", "ann: Bob mentioned you in #launch")
	w.say("laptop", w.launch, message.Post{Body: "@ann done, @bob"})
	w.want("the agent of a person speaks for them", "ann: Bob mentioned you in #launch")
	w.say("robot", w.launch, message.Post{Body: "@carol done"})
	w.want("a bot speaks for itself", "carol: Robot mentioned you in #launch")
	w.say("robot", w.launch, message.Post{Body: "@ann done"})
	w.want("also to its owner", "ann: Robot mentioned you in #launch")
	asked := w.say("ann", w.launch, message.Post{Body: "@robot go"})
	w.say("robot", w.launch, message.Post{Body: "done", Thread: asked.ID})
	w.want("a bot answers its owner", "ann: Robot replied to you in #launch")

	root := w.say("ann", w.launch, message.Post{Body: "ideas?"})
	w.want("one's own")
	w.say("bob", w.launch, message.Post{Body: "one", Thread: root.ID})
	w.want("an answer", "ann: Bob replied to you in #launch")
	w.say("carol", w.launch, message.Post{Body: "@bob @ann two", Thread: root.ID})
	w.want("an answer with a mention is told once", "ann: Carol mentioned you in #launch", "bob: Carol mentioned you in #launch")
	w.say("ann", w.launch, message.Post{Body: "three", Thread: root.ID})
	w.want("an answer to oneself")
	byAgent := w.say("helper", w.launch, message.Post{Body: "result"})
	w.say("bob", w.launch, message.Post{Body: "thanks", Thread: byAgent.ID})
	w.want("an answer to an agent is for the agent")

	w.say("carol", w.dm("carol", "laptop"), message.Post{Body: "run it"})
	w.want("the owner of an agent is not told what others ask of it")
	w.say("laptop", w.dm("carol", "laptop"), message.Post{Body: "done"})
	w.want("an agent answers someone", "carol: Laptop wrote to you")
	w.say("bob", w.dm("bob", "laptop"), message.Post{Body: "run it"})
	w.say("laptop", w.dm("bob", "laptop"), message.Post{Body: "done"})
	w.want("one's own agent", "bob: Laptop wrote to you")
	w.say("robot", w.dm("ann", "robot"), message.Post{Body: "done"})
	w.want("one's own bot", "ann: Robot wrote to you")
	w.say("laptop", w.dm("laptop", "helper"), message.Post{Body: "agent to agent"})
	w.want("between agents")
}

func TestWhatANoticeSays(t *testing.T) {
	w := newWorld(t)
	in := w.dm("bob", "ann")
	root := w.say("bob", in, message.Post{Body: "a secret"})
	w.say("bob", in, message.Post{Body: "another", Thread: root.ID})
	w.now = w.now.Add(push.Wait)
	_, err := w.svc.SendDue(ctx)
	w.ok(err)
	sent := w.sender.Take()
	if len(sent) != 2 || sent[0].Text.Tag == sent[1].Text.Tag {
		t.Fatalf("sent %+v, want one of the conversation and one of its thread", sent)
	}
	urls := []string{}
	for _, s := range sent {
		if strings.Contains(s.Text.Title+s.Text.Body, "secret") || s.Text.Body != "Acme" {
			t.Fatalf("it says %+v", s.Text)
		}
		urls = append(urls, s.Text.URL)
	}
	slices.Sort(urls)
	at := "https://ahoy.test/s/acme/dms/" + in.String()
	if !slices.Equal(urls, []string{at, at + "?thread=" + root.ID.String()}) {
		t.Fatalf("opens %q", urls)
	}
}

func TestANoticeGoesWithoutItsNumber(t *testing.T) {
	w := newWorld(t)
	for _, want := range []int{7, push.Unknown} {
		w.pending.broken = want == push.Unknown
		w.say("bob", w.dm("bob", "ann"), message.Post{Body: "hello"})
		w.now = w.now.Add(push.Wait)
		_, err := w.svc.SendDue(ctx)
		w.ok(err)
		if sent := w.sender.Take(); len(sent) != 1 || sent[0].Text.Pending != want {
			t.Fatalf("sent %+v, want one with %d", sent, want)
		}
	}
}

func TestOnlyWhatStillMattersIsSent(t *testing.T) {
	for name, meanwhile := range map[string]func(*world, message.View){
		"it was read": func(w *world, m message.View) {
			w.ok(w.messages.MarkRead(ctx, w.tenant, w.who["carol"].User, w.launch, message.Read{Seq: m.Seq}))
		},
		"it was deleted": func(w *world, m message.View) {
			w.ok(w.messages.Delete(ctx, w.tenant, w.who["bob"], w.launch, m.ID))
		},
		"they left the channel": func(w *world, _ message.View) {
			w.ok(w.rooms.Leave(ctx, w.tenant, w.who["carol"].User, w.launch))
		},
		"they left the team": func(w *world, _ message.View) { w.places.away[w.who["carol"].User] = true },
		"they turned it off": func(w *world, _ message.View) {
			w.ok(w.svc.Remove(ctx, w.tenant, w.who["carol"].User, w.phones["carol"].ID))
		},
		"they signed out": func(w *world, _ message.View) {
			w.ok(w.svc.EndSession(ctx, w.who["carol"].User, w.phones["carol"].Session))
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			m := w.say("bob", w.launch, message.Post{Body: "@carol look"})
			if _, err := w.svc.SendDue(ctx); err != nil || len(w.sent()) > 0 {
				t.Fatalf("it did not wait (%v)", err)
			}
			meanwhile(w, m)
			w.want(name)
		})
	}
}

func TestPreferences(t *testing.T) {
	w := newWorld(t)
	ann := w.who["ann"].User
	w.ok(w.svc.SetPreferences(ctx, w.tenant, ann, push.Preferences{Direct: true}))
	w.say("bob", w.launch, message.Post{Body: "@ann look"})
	w.want("mentions are off")
	w.say("bob", w.dm("bob", "ann"), message.Post{Body: "hi"})
	w.want("direct messages are on", "ann: Bob wrote to you")
	o, err := w.svc.Overview(ctx, w.tenant, ann)
	w.ok(err)
	if o.Preferences != (push.Preferences{Direct: true}) || o.PublicKey == "" || len(o.Devices) != 1 {
		t.Fatalf("overview %+v", o)
	}
}

func TestWhatWaits(t *testing.T) {
	w := newWorld(t)
	ann := w.who["ann"].User
	helper := room.Named{Name: "Helper"}
	d := draft.View{Agent: helper}
	d.ID, d.State = identity.NewDraftID(), draft.StateReady
	item := inbox.View{Agent: helper}
	item.ID, item.State = identity.NewInboxItemID(), inbox.StateAwaiting
	p := contextdoc.ProposalView{By: helper}
	p.ID = identity.NewContextProposalID()
	tell := func() {
		w.ok(w.svc.Left(ctx, w.tenant, push.Waits{Kind: push.KindDraft, User: ann, Room: w.launch, Subject: d.ID.String(), At: w.now}))
		w.ok(w.svc.Left(ctx, w.tenant, push.Waits{Kind: push.KindApproval, User: ann, Room: w.launch, Subject: item.ID.String(), At: w.now}))
		w.ok(w.svc.Proposed(ctx, w.tenant, w.launch, p.ID, w.now))
	}
	tell()
	w.want("all was decided meanwhile")
	w.drafts.items, w.inboxes.items, w.contexts.items = []draft.View{d}, []inbox.View{item}, []contextdoc.ProposalView{p}
	tell()
	w.want("what waits for ann, who manages the channel",
		"ann: A message for Helper needs your approval", "ann: Helper left something for you to send", "ann: Helper proposed a change in #launch")
}

func TestDevices(t *testing.T) {
	w := newWorld(t)
	ann, bob := w.who["ann"].User, w.who["bob"].User
	phone := w.phones["ann"]
	input := push.Register{Name: "New name", Address: pushtest.Address("moved")}
	session := identity.NewSessionID()
	if _, err := w.svc.Renew(ctx, w.tenant, bob, session, phone.ID, input); !isNotFound(err) {
		t.Fatalf("bob renewed the phone of ann: %v", err)
	}
	w.now = w.now.Add(push.Idle - time.Minute)
	d, err := w.svc.Renew(ctx, w.tenant, ann, session, phone.ID, input)
	w.ok(err)
	if d.ID != phone.ID || d.Session != session || d.Name != "New name" {
		t.Fatalf("renewed %+v", d)
	}
	if err := w.svc.Remove(ctx, w.tenant, bob, phone.ID); !isNotFound(err) {
		t.Fatalf("bob removed the phone of ann: %v", err)
	}
	if err := w.svc.Test(ctx, w.tenant, bob, phone.ID); !isNotFound(err) {
		t.Fatalf("bob wrote to the phone of ann: %v", err)
	}
	w.ok(w.svc.Test(ctx, w.tenant, ann, phone.ID))
	if got := w.sent(); !slices.Equal(got, []string{"moved: Notifications work"}) {
		t.Fatalf("sent %q", got)
	}
	w.now = w.now.Add(2 * time.Minute)
	w.say("ann", w.dm("ann", "bob"), message.Post{Body: "hi"})
	w.want("Ahoy was not opened there for a month")

	w.ok(w.svc.EndSession(ctx, ann, identity.SessionID{}))
	w.ok(w.svc.EndSession(ctx, ann, phone.Session))
	o, err := w.svc.Overview(ctx, w.tenant, ann)
	w.ok(err)
	if len(o.Devices) != 1 {
		t.Fatal("signing out of a former session turned it off")
	}
	w.ok(w.svc.EndSession(ctx, ann, session))
	if _, err := w.svc.Renew(ctx, w.tenant, ann, session, phone.ID, input); !isNotFound(err) {
		t.Fatalf("opening Ahoy brought back a device that was removed: %v", err)
	}

	for i := range push.MaxDevices + 2 {
		w.now = w.now.Add(time.Second)
		w.register("ann", strings.Repeat("x", i+1))
	}
	o, err = w.svc.Overview(ctx, w.tenant, ann)
	w.ok(err)
	if len(o.Devices) != push.MaxDevices || o.Devices[0].Endpoint != pushtest.Address(strings.Repeat("x", push.MaxDevices+2)).Endpoint {
		t.Fatalf("%d devices", len(o.Devices))
	}
	for _, e := range w.events.Events() {
		if strings.Contains(string(e.Payload), "push.apple.com") || strings.Contains(e.Summary, "push.apple.com") {
			t.Fatalf("an event has the address: %s", e.Payload)
		}
	}
}

func TestADeviceWithoutAnAddressWaitsToBeRenewed(t *testing.T) {
	w := newWorld(t)
	ann, phone := w.who["ann"].User, w.phones["ann"]
	unread := phone
	unread.Address = push.Address{}
	_, err := w.repo.RenewDevice(ctx, unread)
	w.ok(err)
	w.say("bob", w.dm("bob", "ann"), message.Post{Body: "hi"})
	w.want("there is nowhere to send it")
	var ex *errx.Error
	if err := w.svc.Test(ctx, w.tenant, ann, phone.ID); !errx.As(err, &ex) || ex.Type != errx.TypeBusiness {
		t.Fatalf("tested: %v", err)
	}
	_, err = w.svc.Renew(ctx, w.tenant, ann, phone.Session, phone.ID, push.Register{Name: "phone", Address: phone.Address})
	w.ok(err)
	w.say("bob", w.dm("bob", "ann"), message.Post{Body: "hi"})
	w.want("Ahoy was opened there", "ann: Bob wrote to you")

	w.now = w.now.Add(push.Forgotten + time.Minute)
	w.ok(w.svc.Forget(ctx))
	if all, err := w.repo.Devices(ctx, ann, time.Time{}); err != nil || len(all) != 0 {
		t.Fatalf("%d devices, %v", len(all), err)
	}
}

func TestWhatFails(t *testing.T) {
	w := newWorld(t)
	w.sender.Err = errx.External("the service is down")
	w.say("bob", w.dm("bob", "ann"), message.Post{Body: "hi"})
	w.now = w.now.Add(push.Wait)
	if n, err := w.svc.SendDue(ctx); err == nil || n != 0 {
		t.Fatalf("sent %d, %v", n, err)
	}
	w.sender.Err = nil
	if n, err := w.svc.SendDue(ctx); err != nil || n != 0 {
		t.Fatalf("it did not wait to try again: %d, %v", n, err)
	}
	w.now = w.now.Add(time.Minute)
	w.want("the second time", "ann: Bob wrote to you")
	w.now = w.now.Add(time.Hour)
	w.want("it is sent once")

	w.sender.Err = errx.External("the service is down")
	w.say("bob", w.dm("bob", "ann"), message.Post{Body: "hi"})
	w.now = w.now.Add(push.Lasts)
	if _, err := w.svc.SendDue(ctx); err == nil {
		t.Fatal("it did not fail")
	}
	w.sender.Err = nil
	w.now = w.now.Add(push.Lasts)
	w.want("old news")

	w.sender.Err = push.ErrGone()
	w.say("bob", w.dm("bob", "ann"), message.Post{Body: "hi"})
	w.want("the browser turned it off")
	o, err := w.svc.Overview(ctx, w.tenant, w.who["ann"].User)
	w.ok(err)
	if len(o.Devices) != 0 || w.events.Types()[len(w.events.Types())-1] != push.EventDeviceRemoved {
		t.Fatalf("it is still there: %+v", o.Devices)
	}
}

func isNotFound(err error) bool {
	var ex *errx.Error
	return errx.As(err, &ex) && ex.Type == errx.TypeNotFound
}
