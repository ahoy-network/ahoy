package gatewaysvc_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/agentsession/adapters/agentsessionmem"
	"github.com/ahoy-network/ahoy/server/internal/agentsession/agentsessionsvc"
	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/contextdoc/adapters/contextdocmem"
	"github.com/ahoy-network/ahoy/server/internal/contextdoc/contextdocsvc"
	"github.com/ahoy-network/ahoy/server/internal/draft"
	"github.com/ahoy-network/ahoy/server/internal/draft/adapters/draftmem"
	"github.com/ahoy-network/ahoy/server/internal/draft/draftsvc"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/file/adapters/filemem"
	"github.com/ahoy-network/ahoy/server/internal/file/filesvc"
	"github.com/ahoy-network/ahoy/server/internal/gateway"
	"github.com/ahoy-network/ahoy/server/internal/gateway/gatewaysvc"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/inbox"
	"github.com/ahoy-network/ahoy/server/internal/inbox/adapters/inboxmem"
	"github.com/ahoy-network/ahoy/server/internal/inbox/inboxsvc"
	"github.com/ahoy-network/ahoy/server/internal/live/livesvc"
	"github.com/ahoy-network/ahoy/server/internal/machine"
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
	"github.com/ahoy-network/ahoy/server/internal/sessionview/sessionviewsvc"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teamfake"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacemem"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacesvc"
)

var ctx = context.Background()

// seat is someone in a team.
type seat struct {
	tenant identity.TenantID
	user   identity.UserID
}

// directory is some teams whose members can be changed, or made unreachable.
type directory struct {
	team.Places
	mu    sync.Mutex
	teams []team.Team
	held  map[seat]team.Standing
	down  bool
	mute  identity.TenantID // does not answer
	calls int
}

func (d *directory) Mine(_ context.Context, user identity.UserID) ([]team.Team, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []team.Team
	for _, t := range d.teams {
		if _, in := d.held[seat{t.Tenant, user}]; in {
			out = append(out, t)
		}
	}
	return out, nil
}

func (d *directory) Admit(_ context.Context, tenant identity.TenantID, user identity.UserID) (team.Admission, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, t := range d.teams {
		if _, in := d.held[seat{tenant, user}]; in && t.Tenant == tenant {
			return team.Admission{Team: t}, nil
		}
	}
	return team.Admission{}, team.ErrNoTeam()
}

func (d *directory) Enter(ctx context.Context, visitor team.Visitor, slug string) (team.Place, error) {
	for _, t := range d.teams {
		if t.Slug != slug {
			continue
		}
		st, err := d.Standing(ctx, t.Tenant, visitor.User)
		if err == nil && !st.Active {
			err = team.ErrNoTeam()
		}
		return team.Place{Team: t, Standing: st}, err
	}
	return team.Place{}, team.ErrNoTeam()
}

func (d *directory) Standing(_ context.Context, tenant identity.TenantID, user identity.UserID) (team.Standing, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls++
	if d.down || tenant == d.mute {
		return team.Standing{}, errors.New("iamkit is down")
	}
	return d.held[seat{tenant, user}], nil
}

func (d *directory) Recent(ctx context.Context, tenant identity.TenantID, user identity.UserID) (team.Standing, error) {
	return d.Standing(ctx, tenant, user)
}

func (d *directory) Active(context.Context, identity.TenantID) ([]identity.UserID, error) {
	return nil, errors.New("not used")
}

// set changes someone in the first team.
func (d *directory) set(user identity.UserID, s team.Standing) { d.setIn(d.teams[0].Tenant, user, s) }

func (d *directory) setIn(tenant identity.TenantID, user identity.UserID, s team.Standing) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.held[seat{tenant, user}] = s
}

// leave takes someone out of a team as Ahoy writes it, at once.
func (d *directory) leave(tenant identity.TenantID, user identity.UserID) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.held, seat{tenant, user})
}

func member(ps ...permission.Permission) team.Standing {
	return team.Standing{Active: true, Permissions: ps}
}

var all = []permission.Permission{
	permission.WorkspaceRead, permission.WorkspaceWrite, permission.RoomRead, permission.RoomWrite,
	permission.MessageSend, permission.ContextWrite,
}

// world is a team of ann and bob. ann owns the room "launch" and the agents
// laptop (in it) and spare (not in it); bob has the agent server, also in it.
type world struct {
	drafts     *draftsvc.Service
	notices    *noticesvc.Service
	files      *filesvc.Service
	workspaces *workspacesvc.Service
	t          *testing.T
	svc        *gatewaysvc.Service
	team       *directory
	rooms      *roomsvc.Service
	messages   *messagesvc.Service
	inbox      *inboxsvc.Service
	live       *livesvc.Service
	told       *notices
	tenant     identity.TenantID
	room       identity.RoomID
	secret     identity.RoomID // private, ann and bob only
	agents     map[string]gateway.Agent
	people     person.Repository
	limit      identity.TenantID // the one team every machine serves now
}

// limits answers for the machines, which need not be signed in here.
type limits struct{ *world }

func (l limits) Get(_ context.Context, user identity.UserID, id identity.MachineID) (machine.Machine, error) {
	return machine.Machine{ID: id, User: user, Only: l.limit}, nil
}

func (l limits) List(context.Context, identity.UserID, bool, query.Pagination) (query.Paginated[machine.Machine], error) {
	return query.Paginated[machine.Machine]{}, nil
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, team: &directory{held: map[seat]team.Standing{}}, tenant: identity.NewTenantID(), agents: map[string]gateway.Agent{}}
	w.team.teams = []team.Team{{Tenant: w.tenant, Slug: "acme", Name: "Acme"}}
	people, users := personmem.New(), map[string]identity.UserID{}
	for _, h := range []string{"ann", "bob", "eve"} {
		users[h] = identity.NewUserID()
		_, err := people.Create(ctx, person.Person{Tenant: w.tenant, User: users[h], Handle: h, Profile: person.Profile{Name: "Name " + h}})
		w.ok(err)
		w.team.set(users[h], member(all...))
	}
	quiet, plans := &eventtest.Recorder{}, platformoss.UnlimitedPlans{}
	workspaces := workspacesvc.New(workspacemem.New(), plans, txn.Inline{}, quiet)
	peopleSvc := personsvc.New(people, txn.Inline{}, quiet)
	w.rooms = roomsvc.New(roomsvc.Deps{
		Guests: teamfake.Guests{}, Repository: roommem.New(), People: peopleSvc, Workspaces: workspaces, Plans: plans, Tx: txn.Inline{}, Events: quiet,
	})
	r, err := w.rooms.Create(ctx, w.tenant, users["ann"], room.Settings{Slug: "launch", Name: "Launch"})
	w.ok(err)
	w.room = r.ID
	p, err := w.rooms.Create(ctx, w.tenant, users["ann"], room.Settings{Slug: "secret", Name: "Secret", Visibility: room.VisibilityPrivate})
	w.ok(err)
	w.secret = p.ID
	_, err = w.rooms.AddPerson(ctx, w.tenant, users["ann"], r.ID, room.AddPerson{User: users["bob"], Role: room.RoleMember})
	w.ok(err)
	for _, a := range []struct{ owner, handle string }{{"ann", "laptop"}, {"ann", "spare"}, {"bob", "server"}} {
		visibility := workspace.VisibilityTeam
		if a.handle == "spare" {
			visibility = workspace.VisibilityPrivate // nobody showed it
		}
		x, err := workspaces.Create(ctx, w.tenant, users[a.owner], workspace.Create{Handle: a.handle, Name: "Agent " + a.handle, Visibility: visibility})
		w.ok(err)
		w.agents[a.handle] = gateway.Agent{
			Tenant: w.tenant, Workspace: x.ID, Owner: users[a.owner], Tool: "test-client",
		}
		if a.handle != "spare" {
			_, err = w.rooms.AddAgent(ctx, w.tenant, users[a.owner], r.ID, room.AddAgent{Workspace: x.ID})
			w.ok(err)
		}
	}
	w.files = filesvc.New(filemem.New(), filemem.NewStorage(), txn.Inline{}, quiet)
	w.messages = messagesvc.New(messagesvc.Deps{Repository: messagemem.New(), Rooms: w.rooms, Files: w.files, Sending: w.files, Tx: txn.Inline{}, Events: quiet})
	w.inbox = inboxsvc.New(inboxsvc.Deps{
		Repository: inboxmem.New(), Messages: w.messages, Rooms: w.rooms, Workspaces: workspaces, Tx: txn.Inline{}, Events: quiet,
	})
	w.drafts = draftsvc.New(draftsvc.Deps{
		Repository: draftmem.New(), Messages: w.messages, Posting: w.messages, Rooms: w.rooms, Workspaces: workspaces, Files: w.files, Sending: w.files, Tx: txn.Inline{}, Events: quiet,
	})
	w.workspaces, w.people = workspaces, people
	docs := contextdocsvc.New(contextdocsvc.Deps{
		Repository: contextdocmem.New(), Rooms: w.rooms, Tx: txn.Inline{}, Events: quiet,
	})
	w.live, w.told = newLive(w.rooms), &notices{}
	sessions := agentsessionsvc.New(agentsessionsvc.Deps{Repository: agentsessionmem.New(), Workspaces: workspaces, Tx: txn.Inline{}, Events: quiet})
	views := sessionviewsvc.New(workspaces)
	w.notices = noticesvc.New(noticesvc.Deps{
		Repository: noticemem.New(), Rooms: w.rooms, Messages: w.messages, Said: w.messages, Files: w.files, Places: w.team, Tx: txn.Inline{}, Events: quiet,
	})
	w.svc = gatewaysvc.New(gatewaysvc.Deps{
		Places: w.team, Machines: limits{w}, Sessions: sessions, Presence: sessions,
		Workspaces: workspaces, Creating: workspaces, People: peopleSvc, Rooms: w.rooms, DMs: w.rooms, Messages: w.messages, Posting: w.messages,
		Inbox: w.inbox, InboxCommands: w.inbox, Drafts: w.drafts, Drafting: w.drafts, Uploading: w.files, Connectors: w.notices, Contexts: docs, Writing: docs, Live: w.live, Notices: w.told, Watching: views, Showing: views,
	})
	return w
}

func (w *world) ok(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func code(err error) string {
	var e *errx.Error
	if errors.As(err, &e) {
		return e.Code
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

func (w *world) send(agent, body string) message.View {
	w.t.Helper()
	m, err := w.svc.Send(ctx, w.agents[agent], gateway.Send{Room: w.room, Body: body})
	w.ok(err)
	return m.View
}

func TestWhoamiAnswersWhoTheAgentIs(t *testing.T) {
	w := newWorld(t)
	got, err := w.svc.Whoami(ctx, w.agents["laptop"])
	w.ok(err)
	if got.Workspace.Handle != "laptop" || got.Owner.Handle != "ann" || len(got.Permissions) != len(all) {
		t.Fatalf("whoami: %+v", got)
	}
}

func TestAccountAnswersWhoAndTheirWorkspaces(t *testing.T) {
	w := newWorld(t)
	ann := w.account("ann")
	servers, err := w.svc.Account(ctx, ann, query.Pagination{})
	w.ok(err)
	if len(servers) != 1 || servers[0].Team.Slug != "acme" {
		t.Fatalf("servers: %+v", servers)
	}
	got := servers[0]
	if got.Person.Handle != "ann" || len(got.Workspaces.Items) != 2 || len(got.Permissions) != len(all) {
		t.Fatalf("account: %+v", got)
	}
	for _, x := range got.Workspaces.Items {
		if x.Owner != ann.Owner {
			t.Fatalf("a workspace of someone else: %+v", x)
		}
	}
	w.team.set(ann.Owner, team.Standing{Permissions: all})
	if _, err := w.svc.Account(ctx, ann, query.Pagination{}); code(err) != "FORBIDDEN" {
		t.Fatalf("someone who left the team: %v", err)
	}
}

func TestContactsShowTheAgentsTheTeamMaySee(t *testing.T) {
	w := newWorld(t)
	_, err := w.svc.Attach(ctx, w.account("ann"), gateway.Pick{Handle: "laptop"})
	w.ok(err)
	// spare is private: only ann's agents know of it.
	for asking, want := range map[string]map[string]bool{
		"laptop": {"ann/laptop": true, "ann/spare": false, "bob/server": false},
		"server": {"ann/laptop": true, "bob/server": false},
	} {
		got, err := w.svc.Contacts(ctx, w.agents[asking], query.Pagination{})
		w.ok(err)
		online := map[string]bool{}
		for _, p := range got.Agents.Items {
			online[p.Handle()] = p.Session != nil && p.Session.Online
		}
		if !maps.Equal(online, want) || got.Agents.Page.Total != len(want) {
			t.Errorf("%s sees %v of %d, want %v", asking, online, got.Agents.Page.Total, want)
		}
	}
}

func TestSendSignsAsTheAgentWithTheClientsTool(t *testing.T) {
	w := newWorld(t)
	m := w.send("laptop", "hello team")
	a := w.agents["laptop"]
	if m.Author.User != a.Owner || m.Author.Workspace != a.Workspace || m.Author.Tenant != w.tenant || m.Author.Tool != "test-client" || m.By.Handle != "ann/laptop" {
		t.Fatalf("author: %+v by %+v", m.Author, m.By)
	}
}

func TestSendThatRepeatsItsClientKeyIsOneMessage(t *testing.T) {
	w := newWorld(t)
	a := w.agents["laptop"]
	first, err := w.svc.Send(ctx, a, gateway.Send{Room: w.room, Body: "once", ClientKey: "k-1"})
	w.ok(err)
	second, err := w.svc.Send(ctx, a, gateway.Send{Room: w.room, Body: "once", ClientKey: "k-1"})
	w.ok(err)
	if first.ID != second.ID {
		t.Fatalf("two messages: %s and %s", first.ID, second.ID)
	}
}

func TestSendToSomeoneOpensTheDirectMessage(t *testing.T) {
	w := newWorld(t)
	laptop, server, eve := w.agents["laptop"], w.agents["server"], room.Participant{}
	people, err := w.svc.Contacts(ctx, laptop, query.Pagination{})
	w.ok(err)
	for _, p := range people.People.Items {
		if p.Handle == "eve" {
			eve.User = p.User
		}
	}

	first, err := w.svc.Send(ctx, laptop, gateway.Send{To: "eve", Body: "hello", ClientKey: "k-1"})
	w.ok(err)
	if first.By.Handle != "ann/laptop" || first.Room == w.room {
		t.Fatalf("sent: %+v", first)
	}
	for who, p := range map[string]room.Participant{"eve": eve, "the owner": {User: laptop.Owner}} {
		if page, err := w.messages.List(ctx, w.tenant, p, first.Room, message.Range{}); err != nil || len(page.Items) != 1 {
			t.Fatalf("%s reads it: %v %+v", who, err, page.Items)
		}
	}
	for _, to := range []string{"@eve", " Eve "} {
		again, err := w.svc.Send(ctx, laptop, gateway.Send{To: to, Body: "hello", ClientKey: "k-1"})
		w.ok(err)
		if again.ID != first.ID {
			t.Fatalf("%q made a second message", to)
		}
	}

	toServer, err := w.svc.Send(ctx, laptop, gateway.Send{To: "bob/server", Body: "can you deploy?"})
	w.ok(err)
	w.ok(w.inbox.Receive(ctx, w.tenant, toServer.ID))
	box, err := w.svc.Inbox(ctx, server, "", query.Pagination{})
	w.ok(err)
	if len(box.Items) != 1 || box.Items[0].Said.ID != toServer.ID || box.Items[0].Reason != inbox.ReasonDM {
		t.Fatalf("bob's agent was sent: %+v", box.Items)
	}
	back, err := w.svc.Send(ctx, server, gateway.Send{To: "ann/laptop", Body: "done"})
	w.ok(err)
	if back.Room != toServer.Room {
		t.Fatal("the answer went to another conversation")
	}
}

func TestABotIsCalledByItsOwnName(t *testing.T) {
	w := newWorld(t)
	laptop, server := w.agents["laptop"], w.agents["server"]
	for handle, visibility := range map[string]workspace.Visibility{"helper": workspace.VisibilityTeam, "hidden": workspace.VisibilityPrivate} {
		_, err := w.workspaces.Create(ctx, w.tenant, server.Owner, workspace.Create{Handle: handle, Name: handle, Visibility: visibility, Bot: true})
		w.ok(err)
	}
	first, err := w.svc.Send(ctx, laptop, gateway.Send{To: "@helper", Body: "hello"})
	w.ok(err)
	again, err := w.svc.Send(ctx, laptop, gateway.Send{To: "helper", Body: "and this"})
	w.ok(err)
	if first.Room != again.Room {
		t.Fatal("two conversations with one bot")
	}
	known, err := w.svc.Contacts(ctx, laptop, query.Pagination{})
	w.ok(err)
	if !slices.ContainsFunc(known.Agents.Items, func(p gateway.Peer) bool { return p.Handle() == "helper" }) {
		t.Fatalf("contacts: %+v", known.Agents.Items)
	}
	_, hidden := w.svc.Send(ctx, laptop, gateway.Send{To: "hidden", Body: "x"})
	_, nobody := w.svc.Send(ctx, laptop, gateway.Send{To: "nobody", Body: "x"})
	if code(hidden) != "NOT_FOUND" || hidden.Error() != nobody.Error() {
		t.Fatalf("one it may not find: %v, one there is not: %v", hidden, nobody)
	}
}

func TestSendToSomeoneThatIsRefusedOpensNothing(t *testing.T) {
	w := newWorld(t)
	laptop := w.agents["laptop"]
	for what, tc := range map[string]struct {
		agent string
		input gateway.Send
		want  string
	}{
		"nowhere":                {"laptop", gateway.Send{Body: "x"}, "VALIDATION"},
		"both":                   {"laptop", gateway.Send{Room: w.room, To: "bob", Body: "x"}, "VALIDATION"},
		"empty text":             {"laptop", gateway.Send{To: "bob", Body: " "}, "VALIDATION"},
		"itself":                 {"laptop", gateway.Send{To: "ann/laptop", Body: "x"}, "VALIDATION"},
		"unknown person":         {"laptop", gateway.Send{To: "zoe", Body: "x"}, "NOT_FOUND"},
		"unknown agent":          {"laptop", gateway.Send{To: "bob/nope", Body: "x"}, "NOT_FOUND"},
		"no agent after the bar": {"laptop", gateway.Send{To: "bob/", Body: "x"}, "NOT_FOUND"},
		"an agent nobody showed": {"server", gateway.Send{To: "ann/spare", Body: "x"}, "NOT_FOUND"},
		"only an at sign":        {"laptop", gateway.Send{To: "@", Body: "x"}, "NOT_FOUND"},
		"a malformed client key": {"laptop", gateway.Send{To: "bob", Body: "x", ClientKey: "a b"}, "VALIDATION"},
	} {
		if _, err := w.svc.Send(ctx, w.agents[tc.agent], tc.input); code(err) != tc.want {
			t.Errorf("%s: got %v, want %s", what, err, tc.want)
		}
	}
	w.team.set(laptop.Owner, member(permission.WorkspaceRead, permission.RoomRead))
	if _, err := w.svc.Send(ctx, laptop, gateway.Send{To: "bob", Body: "x"}); code(err) != "FORBIDDEN" {
		t.Errorf("without message:send: %v", err)
	}
	for _, a := range []string{"laptop", "server"} {
		got, err := w.svc.Contacts(ctx, w.agents[a], query.Pagination{})
		w.ok(err)
		if len(got.Places) != 1 {
			t.Errorf("%s was left in a conversation: %+v", a, got.Places)
		}
	}
}

func TestAnAgentOutsideARoomCannotWriteOrReadIt(t *testing.T) {
	w := newWorld(t)
	spare := w.agents["spare"]
	if _, err := w.svc.Send(ctx, spare, gateway.Send{Room: w.secret, Body: "hi"}); code(err) != "NOT_FOUND" {
		t.Fatalf("private room: %v", err)
	}
	if _, err := w.svc.History(ctx, spare, w.secret, gateway.Range{}); code(err) != "NOT_FOUND" {
		t.Fatalf("history of a private room: %v", err)
	}
	if _, err := w.svc.Context(ctx, spare, w.secret); code(err) != "NOT_FOUND" {
		t.Fatalf("context of a private room: %v", err)
	}
	// An agent of someone outside the private room, even in a public one.
	if _, err := w.svc.History(ctx, w.agents["server"], w.secret, gateway.Range{}); code(err) != "NOT_FOUND" {
		t.Fatalf("bob's agent: %v", err)
	}
}

func TestAnAgentNeverExceedsItsOwnersRole(t *testing.T) {
	w := newWorld(t)
	r, err := w.rooms.Create(ctx, w.tenant, w.agents["server"].Owner, room.Settings{Slug: "bobs", Name: "Bobs"})
	w.ok(err)
	ann := w.agents["laptop"].Owner
	bob := w.agents["server"].Owner
	annIn, err := w.rooms.AddPerson(ctx, w.tenant, bob, r.ID, room.AddPerson{User: ann, Role: room.RoleMember})
	w.ok(err)
	_, err = w.rooms.AddAgent(ctx, w.tenant, ann, r.ID, room.AddAgent{Workspace: w.agents["laptop"].Workspace, Role: room.RoleMember})
	w.ok(err)
	if _, err := w.svc.Send(ctx, w.agents["laptop"], gateway.Send{Room: r.ID, Body: "as a member"}); err != nil {
		t.Fatalf("a member's agent: %v", err)
	}
	_, err = w.rooms.ChangeRole(ctx, w.tenant, bob, r.ID, annIn.ID, room.ChangeRole{Role: room.RoleObserver})
	w.ok(err)
	if _, err := w.svc.Send(ctx, w.agents["laptop"], gateway.Send{Room: r.ID, Body: "hi"}); code(err) != "FORBIDDEN" {
		t.Fatalf("an observer's agent wrote: %v", err)
	}
}

func TestTheOwnersCurrentPermissionsDecideEachCall(t *testing.T) {
	w := newWorld(t)
	laptop := w.agents["laptop"]
	w.team.set(laptop.Owner, member(permission.WorkspaceRead, permission.RoomRead))
	if _, err := w.svc.Send(ctx, laptop, gateway.Send{Room: w.room, Body: "hi"}); code(err) != "FORBIDDEN" {
		t.Fatalf("send without message:send: %v", err)
	}
	if _, err := w.svc.UpdateContext(ctx, laptop, gateway.Write{Room: w.room, Section: contextdoc.SectionGoal, Body: "x"}); code(err) != "FORBIDDEN" {
		t.Fatalf("context without context:write: %v", err)
	}
	if _, err := w.svc.Acknowledge(ctx, laptop, nil); code(err) != "FORBIDDEN" {
		t.Fatalf("ack without workspace:write: %v", err)
	}
	if _, err := w.svc.History(ctx, laptop, w.room, gateway.Range{}); err != nil {
		t.Fatalf("reading is still allowed: %v", err)
	}
	// ann's other agent is stopped by the same owner's standing; bob's is not.
	if _, err := w.svc.Send(ctx, w.agents["spare"], gateway.Send{Room: w.room, Body: "hi"}); code(err) != "FORBIDDEN" {
		t.Fatalf("spare: %v", err)
	}
	w.send("server", "bob is fine")
}

func TestAnOwnerWhoLeftTheTeamStopsEveryCall(t *testing.T) {
	w := newWorld(t)
	laptop := w.agents["laptop"]
	w.team.set(laptop.Owner, team.Standing{Permissions: all})
	calls := []func() error{
		func() error { _, err := w.svc.Whoami(ctx, laptop); return err },
		func() error { _, err := w.svc.Contacts(ctx, laptop, query.Pagination{}); return err },
		func() error { _, err := w.svc.Send(ctx, laptop, gateway.Send{Room: w.room, Body: "x"}); return err },
		func() error { _, err := w.svc.Inbox(ctx, laptop, "", query.Pagination{}); return err },
		func() error { _, err := w.svc.History(ctx, laptop, w.room, gateway.Range{}); return err },
		func() error { _, err := w.svc.Context(ctx, laptop, w.room); return err },
	}
	for i, call := range calls {
		if err := call(); code(err) != "FORBIDDEN" {
			t.Fatalf("call %d: %v", i, err)
		}
	}
}

func TestNotKnowingTheStandingRefusesTheCall(t *testing.T) {
	w := newWorld(t)
	w.team.down = true
	_, err := w.svc.History(ctx, w.agents["laptop"], w.room, gateway.Range{})
	if code(err) != "EXTERNAL" {
		t.Fatalf("history while iamkit is down: %v", err)
	}
	if _, err := w.svc.Send(ctx, w.agents["laptop"], gateway.Send{Room: w.room, Body: "x"}); code(err) != "EXTERNAL" {
		t.Fatalf("send while iamkit is down: %v", err)
	}
}

func TestHistoryAndThreadsShowWhatTheAgentMayRead(t *testing.T) {
	w := newWorld(t)
	root := w.send("laptop", "question")
	reply, err := w.svc.Send(ctx, w.agents["server"], gateway.Send{Room: w.room, Body: "answer", Thread: root.ID})
	w.ok(err)
	page, err := w.svc.History(ctx, w.agents["server"], w.room, gateway.Range{})
	w.ok(err)
	if len(page.Items) != 1 || page.Items[0].ID != root.ID {
		t.Fatalf("history: %+v", page.Items)
	}
	for _, from := range []identity.MessageID{root.ID, reply.ID} {
		th, err := w.svc.Thread(ctx, w.agents["laptop"], w.room, from, gateway.Range{})
		w.ok(err)
		if th.Root.ID != root.ID || len(th.Replies.Items) != 1 || th.Replies.Items[0].ID != reply.ID {
			t.Fatalf("thread from %s: %+v", from, th)
		}
	}
	// A message of another room is NotFound, even by its id.
	if _, err := w.svc.Thread(ctx, w.agents["laptop"], w.secret, root.ID, gateway.Range{}); code(err) != "NOT_FOUND" {
		t.Fatalf("a message from another room: %v", err)
	}
}

func TestContactsListTheTeamAndTheAgentsRooms(t *testing.T) {
	w := newWorld(t)
	got, err := w.svc.Contacts(ctx, w.agents["laptop"], query.Pagination{})
	w.ok(err)
	if got.People.Page.Total != 3 {
		t.Fatalf("people: %+v", got.People)
	}
	if len(got.Places) != 1 || got.Places[0].Room.ID != w.room || got.Places[0].Role != room.RoleMember {
		t.Fatalf("places: %+v", got.Places)
	}
	none, err := w.svc.Contacts(ctx, w.agents["spare"], query.Pagination{})
	w.ok(err)
	if len(none.Places) != 0 {
		t.Fatalf("an agent in no room: %+v", none.Places)
	}
}

func TestInboxIsReadAndAcknowledgedOnlyByItsAgent(t *testing.T) {
	w := newWorld(t)
	m := w.send("server", "hey @ann/laptop")
	w.ok(w.inbox.Receive(ctx, w.tenant, m.ID))
	laptop := w.agents["laptop"]
	page, err := w.svc.Inbox(ctx, laptop, "", query.Pagination{})
	w.ok(err)
	if len(page.Items) != 1 || page.Items[0].Said.ID != m.ID {
		t.Fatalf("inbox: %+v", page.Items)
	}
	item := page.Items[0].ID
	// Another agent's inbox shows nothing, and its item cannot be closed.
	if other, err := w.svc.Inbox(ctx, w.agents["spare"], "", query.Pagination{}); err != nil || len(other.Items) != 0 {
		t.Fatalf("spare's inbox: %v %+v", err, other.Items)
	}
	closed, err := w.svc.Acknowledge(ctx, w.agents["spare"], []identity.InboxItemID{item})
	w.ok(err)
	if len(closed.Done) != 0 || len(closed.Failed) != 1 {
		t.Fatalf("spare closed another's item: %+v", closed)
	}
	closed, err = w.svc.Acknowledge(ctx, laptop, []identity.InboxItemID{item, identity.NewInboxItemID()})
	w.ok(err)
	if len(closed.Done) != 1 || len(closed.Failed) != 1 || closed.Done[0] != item {
		t.Fatalf("acknowledge: %+v", closed)
	}
	if after, err := w.svc.Inbox(ctx, laptop, inbox.StatePending, query.Pagination{}); err != nil || len(after.Items) != 0 {
		t.Fatalf("pending after ack: %v %+v", err, after.Items)
	}
}

func TestUpdateContextConflictCarriesWhatIsThereNow(t *testing.T) {
	w := newWorld(t)
	laptop := w.agents["laptop"]
	first, err := w.svc.UpdateContext(ctx, laptop, gateway.Write{Room: w.room, Section: contextdoc.SectionGoal, Body: "ship"})
	w.ok(err)
	if first.Number != 1 || first.Author.Tool != "test-client" {
		t.Fatalf("first: %+v", first)
	}
	_, err = w.svc.UpdateContext(ctx, w.agents["server"], gateway.Write{Room: w.room, Section: contextdoc.SectionGoal, Base: 1, Body: "ship today"})
	w.ok(err)
	_, err = w.svc.UpdateContext(ctx, laptop, gateway.Write{Room: w.room, Section: contextdoc.SectionGoal, Base: 1, Body: "ship late"})
	var e *errx.Error
	if !errors.As(err, &e) || e.Code != "CONFLICT" {
		t.Fatalf("stale write: %v", err)
	}
	if e.Details["current_version"] != int64(2) || e.Details["current_body"] != "ship today" || e.Details["current_by"] != "bob/server" {
		t.Fatalf("details: %+v", e.Details)
	}
	doc, err := w.svc.Context(ctx, laptop, w.room)
	w.ok(err)
	if doc.Sections[0].Body != "ship today" {
		t.Fatalf("the stale write changed the text: %+v", doc.Sections)
	}
}

// Two agents write to each other in every way a program may, and their owners
// see one exchange per question.
func TestEachQuestionBetweenAgentsHasItsThread(t *testing.T) {
	w := newWorld(t)
	laptop, server := w.agents["laptop"], w.agents["server"]
	send := func(who gateway.Agent, in gateway.Send) message.View {
		t.Helper()
		m, err := w.svc.Send(ctx, who, in)
		w.ok(err)
		return m.View
	}
	one := send(laptop, gateway.Send{To: "bob/server", Body: "can you deploy?"})
	// In this order: with to, only the first answer goes in the thread.
	for _, in := range []gateway.Send{
		{To: "ann/laptop", Body: "on it"},
		{Room: one.Room, Body: "done"},
		{Room: one.Room, Thread: one.ID, Body: "and checked"},
	} {
		if got := send(server, in); got.Thread != one.ID {
			t.Fatalf("%q must go in the thread: %+v", in.Body, got.Message)
		}
	}
	if more := send(laptop, gateway.Send{Room: one.Room, Body: "thanks"}); more.Thread != one.ID {
		t.Fatalf("who asked goes on in the room: %+v", more.Message)
	}
	two := send(laptop, gateway.Send{To: "bob/server", Body: "another thing"})
	three := send(laptop, gateway.Send{To: "bob/server", Body: "and one more"})
	if !two.Thread.IsZero() || !three.Thread.IsZero() || two.Room != one.Room {
		t.Fatalf("each one starts a question: %+v %+v", two.Message, three.Message)
	}

	ask := func(viewer identity.UserID, with message.ExchangesWith) []message.ExchangeView {
		t.Helper()
		got, err := w.messages.Exchanges(ctx, w.tenant, viewer, with, query.Pagination{})
		w.ok(err)
		return got.Items
	}
	got := ask(laptop.Owner, message.ExchangesWith{User: server.Owner})
	if len(got) != 3 || got[2].Root != one.ID || got[2].Messages != 5 || !got[2].Answered || got[0].Answered ||
		got[2].Asker.Handle != "ann/laptop" || len(got[2].To) != 1 || got[2].To[0].Handle != "bob/server" {
		t.Fatalf("ann: %+v", got)
	}
	if got := ask(server.Owner, message.ExchangesWith{User: laptop.Owner}); len(got) != 3 {
		t.Fatalf("bob sees the same: %+v", got)
	}
	people, err := w.svc.Contacts(ctx, laptop, query.Pagination{})
	w.ok(err)
	for _, p := range people.People.Items {
		if p.Handle != "eve" {
			continue
		}
		for _, with := range []identity.UserID{laptop.Owner, server.Owner} {
			if got := ask(p.User, message.ExchangesWith{User: with}); len(got) != 0 {
				t.Fatalf("someone else sees nothing: %+v", got)
			}
		}
	}

	// Neither what the agents said nor one's own counts as unread; a person's does.
	unread := func(who identity.UserID) []message.Unread {
		t.Helper()
		got, err := w.messages.Unread(ctx, w.tenant, who)
		w.ok(err)
		return got
	}
	if got := unread(laptop.Owner); len(got) != 0 {
		t.Fatalf("agents do not call their owners: %+v", got)
	}
	_, err = w.messages.Post(ctx, w.tenant, room.Participant{User: server.Owner}, one.Room, message.Post{Body: "wait for me", Thread: one.ID})
	w.ok(err)
	if got := unread(laptop.Owner); len(got) != 1 || got[0].Messages != 1 {
		t.Fatalf("a person does: %+v", got)
	}
	if got := ask(laptop.Owner, message.ExchangesWith{User: server.Owner}); !got[2].Unread || got[0].Unread {
		t.Fatalf("and the exchange says which: %+v", got)
	}
}

func TestAgentsOfOnePersonShareAnExchange(t *testing.T) {
	w := newWorld(t)
	laptop, spare := w.agents["laptop"], w.agents["spare"]
	m, err := w.svc.Send(ctx, laptop, gateway.Send{To: "ann/spare", Body: "your turn"})
	w.ok(err)
	for _, a := range []gateway.Agent{laptop, spare} {
		got, err := w.messages.Exchanges(ctx, w.tenant, laptop.Owner, message.ExchangesWith{Workspace: a.Workspace}, query.Pagination{})
		w.ok(err)
		if len(got.Items) != 1 || got.Items[0].Root != m.ID || got.Items[0].Asker.Workspace != laptop.Workspace {
			t.Fatalf("in the chat with each one: %+v", got.Items)
		}
	}
	got, err := w.messages.Exchanges(ctx, w.tenant, w.agents["server"].Owner, message.ExchangesWith{Workspace: laptop.Workspace}, query.Pagination{})
	w.ok(err)
	if len(got.Items) != 0 {
		t.Fatalf("only for their owner: %+v", got.Items)
	}
	if _, err := w.messages.Exchanges(ctx, w.tenant, laptop.Owner, message.ExchangesWith{}, query.Pagination{}); code(err) != "VALIDATION" {
		t.Fatalf("with nobody: %v", err)
	}
}

// What an agent writes to others waits for its owner when they review it, also
// what it starts. What it says to another agent of theirs does not.
func TestAnswersWaitForAnOwnerWhoReviewsThem(t *testing.T) {
	w := newWorld(t)
	laptop, server := w.agents["laptop"], w.agents["server"]
	send := func(who gateway.Agent, in gateway.Send) gateway.Sent {
		t.Helper()
		m, err := w.svc.Send(ctx, who, in)
		w.ok(err)
		return m
	}
	held := func(what string, s gateway.Sent) *draft.Draft {
		t.Helper()
		if s.Held == nil || s.Held.Origin != draft.OriginReview || s.Held.State != draft.StateReady || !s.ID.IsZero() {
			t.Fatalf("%s must wait: %+v", what, s)
		}
		return s.Held
	}
	direct := func(what string, s gateway.Sent) message.View {
		t.Helper()
		if s.Held != nil || s.ID.IsZero() {
			t.Fatalf("%s goes by itself: %+v", what, s)
		}
		return s.View
	}
	yes := true
	_, err := w.workspaces.Update(ctx, w.tenant, server.Owner, server.Workspace, workspace.Update{ReviewAnswers: &yes})
	w.ok(err)

	one := direct("a question", send(laptop, gateway.Send{To: "bob/server", Body: "can you deploy?"}))
	answer := held("an answer", send(server, gateway.Send{To: "ann/laptop", Body: "yes", ClientKey: "k"}))
	if answer.Thread != one.ID || answer.Message != one.ID || answer.Owner != server.Owner {
		t.Fatalf("kept: %+v", answer)
	}
	if again := held("the same answer", send(server, gateway.Send{To: "ann/laptop", Body: "yes", ClientKey: "k"})); again.ID != answer.ID {
		t.Fatal("it was kept twice")
	}
	// Otherwise saying it again would be a way around the review.
	w.ok(w.drafts.Drop(ctx, w.tenant, server.Owner, held("what follows it", send(server, gateway.Send{To: "ann/laptop", Body: "yes!"})).ID, draft.Decline{}))
	if got, err := w.messages.List(ctx, w.tenant, room.Participant{User: laptop.Owner}, one.Room, message.Range{Thread: one.ID}); err != nil || len(got.Items) != 0 {
		t.Fatalf("nobody sees it yet: %v %+v", err, got.Items)
	}
	if _, err := w.drafts.Send(ctx, w.tenant, laptop.Owner, answer.ID, draft.Send{Body: "yes"}); code(err) != "NOT_FOUND" {
		t.Fatalf("only its owner decides: %v", err)
	}
	sent, err := w.drafts.Send(ctx, w.tenant, server.Owner, answer.ID, draft.Send{Body: "yes, at noon"})
	w.ok(err)
	said, err := w.messages.Get(ctx, w.tenant, laptop.Participant(), one.Room, sent.Sent)
	w.ok(err)
	if said.Body != "yes, at noon" || said.Thread != one.ID || !said.Reviewed || said.Author.Participant != server.Participant() {
		t.Fatalf("the agent says it, reviewed: %+v", said.Message)
	}
	if m := direct("what was sent", send(server, gateway.Send{To: "ann/laptop", Body: "yes", ClientKey: "k"})); m.ID != said.ID {
		t.Fatal("asking again returns what was sent")
	}

	question := held("a question of its own", send(server, gateway.Send{To: "ann/laptop", Body: "which version?"}))
	if !question.Message.IsZero() || !question.Thread.IsZero() {
		t.Fatalf("it answers nothing: %+v", question)
	}
	open, err := w.drafts.List(ctx, w.tenant, server.Owner, query.Pagination{})
	w.ok(err)
	if len(open.Items) != 1 || len(open.Items[0].To) != 2 {
		t.Fatalf("its owner sees whom it is for: %+v", open.Items)
	}
	held("something in a channel", send(server, gateway.Send{Room: w.room, Body: "deploy done"}))
	ask := direct("a mention", send(laptop, gateway.Send{Room: w.room, Body: "@bob/server is it up?"}))
	dropped := held("an answer in the channel", send(server, gateway.Send{Room: w.room, Body: "it is", ClientKey: "d"}))
	held("an answer in its thread", send(server, gateway.Send{Room: w.room, Thread: ask.ID, Body: "it is"}))
	decided := func() []draft.Decided {
		t.Helper()
		got, err := w.svc.Decided(ctx, server)
		w.ok(err)
		w.ok(w.svc.Told(ctx, server, got))
		return got.Drafts
	}
	if got := decided(); len(got) != 2 || got[0].State != draft.StateDropped || got[0].Tell != draft.TellRead ||
		got[1].State != draft.StateSent || !got[1].Edited || got[1].Said.Body != "yes, at noon" {
		t.Fatalf("what became of the first two: %+v", got)
	}
	w.ok(w.drafts.Drop(ctx, w.tenant, server.Owner, dropped.ID, draft.Decline{Reason: " say since when "}))
	if got, err := w.svc.Decided(ctx, laptop); err != nil || len(got.Drafts) != 0 {
		t.Fatalf("of another agent: %+v %v", got, err)
	}
	if got := decided(); len(got) != 1 || got[0].Reason != "say since when" || got[0].Tell != draft.TellWake || got[0].Answers.ID != ask.ID || got[0].Room.ID != w.room {
		t.Fatalf("and why not: %+v", got)
	}
	if got := decided(); len(got) != 0 {
		t.Fatalf("told once: %+v", got)
	}
	if err := w.drafts.Drop(ctx, w.tenant, server.Owner, question.ID, draft.Decline{Reason: strings.Repeat("x", draft.MaxReasonLen+1)}); code(err) != "VALIDATION" {
		t.Fatalf("a reason too long: %v", err)
	}
	if _, err := w.svc.Send(ctx, server, gateway.Send{Room: w.room, Body: "it is", ClientKey: "d"}); code(err) != "CONFLICT" || !strings.Contains(err.Error(), "since when") {
		t.Fatalf("its owner said no: %v", err)
	}
	direct("an agent without review", send(laptop, gateway.Send{Room: w.room, Thread: ask.ID, Body: "hello?"}))

	w.ok(w.rooms.Trust(ctx, w.tenant, server.Owner, w.room, server.Workspace, true))
	direct("where its owner need not see it", send(server, gateway.Send{Room: w.room, Body: "deployed again"}))
	held("anywhere else", send(server, gateway.Send{To: "ann/laptop", Body: "deployed again"}))
	w.ok(w.rooms.Trust(ctx, w.tenant, server.Owner, w.room, server.Workspace, false))
	held("where its owner sees it again", send(server, gateway.Send{Room: w.room, Body: "and again"}))

	_, err = w.workspaces.Update(ctx, w.tenant, laptop.Owner, laptop.Workspace, workspace.Update{ReviewAnswers: &yes})
	w.ok(err)
	direct("to start", send(w.agents["spare"], gateway.Send{To: "ann/laptop", Body: "mine?"}))
	direct("an answer to an agent of the same person", send(laptop, gateway.Send{To: "ann/spare", Body: "mine"}))
}

// A person asks one of their agents to help with a message to them. The agent
// gets that message only.
func TestAnAgentPreparesAnAnswerForItsOwner(t *testing.T) {
	w := newWorld(t)
	laptop, spare, server := w.agents["laptop"], w.agents["spare"], w.agents["server"]
	ann, bob := room.Participant{User: laptop.Owner}, room.Participant{User: server.Owner}
	dm, err := w.rooms.OpenDM(ctx, w.tenant, bob.User, room.OpenDM{User: ann.User})
	w.ok(err)
	_, err = w.messages.Post(ctx, w.tenant, bob, dm.ID, message.Post{Body: "do not tell your agents"})
	w.ok(err)
	q, err := w.messages.Post(ctx, w.tenant, bob, dm.ID, message.Post{Body: "how is the launch?"})
	w.ok(err)
	mine, err := w.messages.Post(ctx, w.tenant, ann, dm.ID, message.Post{Body: "let me see"})
	w.ok(err)
	ask := func(who identity.UserID, m message.View, agent gateway.Agent) (draft.View, error) {
		return w.drafts.Ask(ctx, w.tenant, who, dm.ID, m.ID, draft.Ask{Workspace: agent.Workspace})
	}
	for name, err := range map[string]error{
		"NOT_FOUND":  func() error { _, err := ask(ann.User, q, server); return err }(),
		"VALIDATION": func() error { _, err := ask(ann.User, mine, laptop); return err }(),
	} {
		if code(err) != name {
			t.Fatalf("want %s: %v", name, err)
		}
	}

	first, err := ask(ann.User, q, spare)
	w.ok(err)
	d, err := ask(ann.User, q, laptop) // instead of the first
	w.ok(err)
	if again, err := ask(ann.User, q, laptop); err != nil || again.ID != d.ID {
		t.Fatalf("asked twice: %v", err)
	}
	if err := w.svc.Prepare(ctx, spare, first.ID, "late", nil); code(err) != "CONFLICT" {
		t.Fatalf("it is no longer needed: %v", err)
	}
	if err := w.svc.Prepare(ctx, spare, d.ID, "not mine", nil); code(err) != "NOT_FOUND" {
		t.Fatalf("another agent: %v", err)
	}

	waking, err := w.drafts.Waking(ctx, w.tenant, laptop.Participant())
	w.ok(err)
	if len(waking.Items) != 1 || waking.Items[0].ID != d.ID {
		t.Fatalf("it wakes the agent: %+v", waking.Items)
	}
	got, err := w.svc.Asked(ctx, laptop, query.Pagination{})
	w.ok(err)
	if len(got.Items) != 1 || got.Items[0].Said.Body != "how is the launch?" || got.Items[0].By.Handle != "bob" {
		t.Fatalf("only that message: %+v", got.Items)
	}
	if _, err := w.svc.History(ctx, laptop, dm.ID, gateway.Range{}); code(err) != "NOT_FOUND" {
		t.Fatalf("and not the conversation: %v", err)
	}
	w.ok(w.svc.Deliver(ctx, laptop, gateway.Heard{Drafts: []identity.DraftID{d.ID}}))
	if waking, err = w.drafts.Waking(ctx, w.tenant, laptop.Participant()); err != nil || len(waking.Items) != 0 {
		t.Fatalf("once: %v %+v", err, waking.Items)
	}

	if _, err := w.drafts.Send(ctx, w.tenant, ann.User, d.ID, draft.Send{Body: "x"}); code(err) != "CONFLICT" {
		t.Fatalf("there is nothing to send yet: %v", err)
	}
	w.ok(w.svc.Prepare(ctx, laptop, d.ID, "on time", nil))
	open, err := w.drafts.List(ctx, w.tenant, ann.User, query.Pagination{})
	w.ok(err)
	if len(open.Items) != 1 || open.Items[0].Body != "on time" || open.Items[0].Agent.Handle != "ann/laptop" {
		t.Fatalf("ann decides: %+v", open.Items)
	}
	if theirs, err := w.drafts.List(ctx, w.tenant, bob.User, query.Pagination{}); err != nil || len(theirs.Items) != 0 {
		t.Fatalf("bob sees nothing: %v %+v", err, theirs.Items)
	}
	sent, err := w.drafts.Send(ctx, w.tenant, ann.User, d.ID, draft.Send{Body: "On time."})
	w.ok(err)
	said, err := w.messages.Get(ctx, w.tenant, bob, dm.ID, sent.Sent)
	w.ok(err)
	if said.Author.Participant != ann || said.PreparedWith != laptop.Workspace || said.With.Handle != "ann/laptop" || said.Body != "On time." || !said.Thread.IsZero() {
		t.Fatalf("ann says it, with her agent: %+v", said)
	}
	if _, err := w.drafts.Send(ctx, w.tenant, ann.User, d.ID, draft.Send{Body: "again"}); code(err) != "CONFLICT" {
		t.Fatalf("sent once: %v", err)
	}

	// A deleted question and a deleted agent take what was open with them.
	again, err := ask(ann.User, q, laptop)
	w.ok(err)
	w.ok(w.drafts.Withdraw(ctx, w.tenant, q.ID))
	if err := w.svc.Prepare(ctx, laptop, again.ID, "x", nil); code(err) != "CONFLICT" {
		t.Fatalf("the question is gone: %v", err)
	}
	_, err = ask(ann.User, q, laptop)
	w.ok(err)
	w.ok(w.drafts.ForgetAgent(ctx, w.tenant, laptop.Workspace))
	if open, err = w.drafts.List(ctx, w.tenant, ann.User, query.Pagination{}); err != nil || len(open.Items) != 0 {
		t.Fatalf("nothing is open: %v %+v", err, open.Items)
	}
}

func TestAnAgentAnswersWhoIsOutsideOnlyWithTheirConnector(t *testing.T) {
	w := newWorld(t)
	laptop := w.agents["laptop"]
	ann := room.Participant{User: laptop.Owner}
	made, err := w.notices.Create(ctx, w.tenant, ann.User, w.room, notice.Create{Name: "WhatsApp", Kind: notice.KindApp})
	w.ok(err)
	ana, err := w.notices.Say(ctx, made.Source, notice.Incoming{ID: "1", Thread: "519", From: "Ana", FromID: "519", Text: "hi"})
	w.ok(err)
	reply := func(a gateway.Agent, key, text string) (gateway.Acted, error) {
		raw, err := json.Marshal(map[string]string{"text": text})
		w.ok(err)
		return w.svc.UseTool(ctx, a, notice.Ask{Name: "whatsapp_reply", Messages: []identity.MessageID{ana}, ClientKey: key, Arguments: raw})
	}
	give := func(grants notice.Grants) {
		w.ok(w.notices.LinkAgent(ctx, w.tenant, ann.User, w.room, made.Source.ID, laptop.Workspace, grants))
	}
	inside, err := w.svc.Send(ctx, laptop, gateway.Send{Room: w.room, Thread: ana, Body: "she is a good client"})
	w.ok(err)
	if inside.Held != nil || inside.Delivery != "" {
		t.Fatalf("what the team reads does not wait, nor go: %+v", inside)
	}
	give(nil)
	for name, a := range map[string]gateway.Agent{"it only hears": laptop, "nobody gave it to this one": w.agents["server"]} {
		if _, err := reply(a, name, "hello"); code(err) != "NOT_FOUND" {
			t.Errorf("%s: %v", name, err)
		}
	}

	give(notice.Grants{"reply": notice.GrantAsk})
	kept, err := reply(laptop, "1", "hello Ana")
	w.ok(err)
	if kept.Sent == nil || kept.Sent.Held == nil || !kept.Sent.Held.ToOutside {
		t.Fatalf("its owner sends it: %+v", kept)
	}
	sent, err := w.drafts.Send(ctx, w.tenant, laptop.Owner, kept.Sent.Held.ID, draft.Send{Body: "hello, Ana"})
	w.ok(err)
	if m, err := w.messages.Get(ctx, w.tenant, ann, w.room, sent.Sent); err != nil || m.Delivery != message.DeliveryWaiting || m.Body != "hello, Ana" || m.Thread != ana {
		t.Fatalf("got %+v %v", m, err)
	}
	give(notice.Grants{"reply": notice.GrantFree})
	for range 2 {
		if by, err := reply(laptop, "2", "size 38"); err != nil || by.Sent == nil || by.Sent.Held != nil || by.Sent.Delivery != message.DeliveryWaiting {
			t.Fatalf("got %+v %v", by, err)
		}
	}
	if page, err := w.messages.List(ctx, w.tenant, ann, w.room, message.Range{Thread: ana}); err != nil || len(page.Items) != 3 {
		t.Fatalf("the same answer went twice: %+v %v", page, err)
	}
}
