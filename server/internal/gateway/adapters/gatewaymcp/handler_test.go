package gatewaymcp_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/agentsession/adapters/agentsessionmem"
	"github.com/ahoy-network/ahoy/server/internal/agentsession/agentsessionsvc"
	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/bottool/adapters/bottoolmem"
	"github.com/ahoy-network/ahoy/server/internal/bottool/bottoolsvc"
	"github.com/ahoy-network/ahoy/server/internal/bottool/bottooltest"
	"github.com/ahoy-network/ahoy/server/internal/botturn/adapters/botturnmem"
	"github.com/ahoy-network/ahoy/server/internal/botturn/botturnsvc"
	"github.com/ahoy-network/ahoy/server/internal/connectedapp"
	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/contextdoc/adapters/contextdocmem"
	"github.com/ahoy-network/ahoy/server/internal/contextdoc/contextdocsvc"
	"github.com/ahoy-network/ahoy/server/internal/draft/adapters/draftmem"
	"github.com/ahoy-network/ahoy/server/internal/draft/draftsvc"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/file/adapters/filemem"
	"github.com/ahoy-network/ahoy/server/internal/file/filesvc"
	"github.com/ahoy-network/ahoy/server/internal/gateway/adapters/gatewaymcp"
	"github.com/ahoy-network/ahoy/server/internal/gateway/gatewaysvc"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/inbox/adapters/inboxmem"
	"github.com/ahoy-network/ahoy/server/internal/inbox/inboxsvc"
	"github.com/ahoy-network/ahoy/server/internal/live/livesvc"
	"github.com/ahoy-network/ahoy/server/internal/machine"
	"github.com/ahoy-network/ahoy/server/internal/machine/adapters/machinemem"
	"github.com/ahoy-network/ahoy/server/internal/machine/machinesvc"
	"github.com/ahoy-network/ahoy/server/internal/message/adapters/messagemem"
	"github.com/ahoy-network/ahoy/server/internal/message/messagesvc"
	"github.com/ahoy-network/ahoy/server/internal/notice/adapters/noticemem"
	"github.com/ahoy-network/ahoy/server/internal/notice/noticesvc"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/person/adapters/personmem"
	"github.com/ahoy-network/ahoy/server/internal/person/personsvc"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/room/adapters/roommem"
	"github.com/ahoy-network/ahoy/server/internal/room/roomsvc"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
	"github.com/ahoy-network/ahoy/server/internal/sessionview/sessionviewsvc"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teamfake"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacemem"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacesvc"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey/adapters/workspacekeymem"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey/workspacekeysvc"
	"github.com/gofiber/fiber/v3"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var ctx = context.Background()

// slowTeam answers that everyone holds every permission, after a delay.
type slowTeam struct {
	team.Places
	in    team.Team
	delay time.Duration
	left  atomic.Bool
	down  atomic.Bool // iamkit does not answer
}

func (t *slowTeam) Standing(ctx context.Context, _ identity.TenantID, _ identity.UserID) (team.Standing, error) {
	select {
	case <-time.After(t.delay):
	case <-ctx.Done():
		return team.Standing{}, ctx.Err()
	}
	if t.down.Load() {
		return team.Standing{}, errors.New("iamkit does not answer")
	}
	if t.left.Load() {
		return team.Standing{}, nil
	}
	return team.Standing{Active: true, Permissions: permission.All()}, nil
}

func (t *slowTeam) Recent(ctx context.Context, tenant identity.TenantID, user identity.UserID) (team.Standing, error) {
	return t.Standing(ctx, tenant, user)
}

func (t *slowTeam) Mine(context.Context, identity.UserID) ([]team.Team, error) {
	return []team.Team{t.in}, nil
}

func (t *slowTeam) Admit(context.Context, identity.TenantID, identity.UserID) (team.Admission, error) {
	return team.Admission{Team: t.in}, nil
}

func (t *slowTeam) Enter(ctx context.Context, v team.Visitor, _ string) (team.Place, error) {
	st, err := t.Standing(ctx, t.in.Tenant, v.User)
	return team.Place{Team: t.in, Standing: st}, err
}

func (t *slowTeam) Active(context.Context, identity.TenantID) ([]identity.UserID, error) {
	return nil, errors.New("not used")
}

// onlyServer returns what whoami says of the one server there is.
func onlyServer(t *testing.T, me map[string]any) map[string]any {
	t.Helper()
	servers, _ := me["servers"].([]any)
	if len(servers) != 1 {
		t.Fatalf("servers: %v", me)
	}
	return servers[0].(map[string]any)
}

// packs are the packages of the bots that have one.
type packs struct {
	botpack.Queries
	of map[identity.ProgramID]botpack.Setup
}

func (p packs) Of(_ context.Context, _ identity.TenantID, id identity.ProgramID) (botpack.Setup, error) {
	s, ok := p.of[id]
	if !ok {
		return s, errx.NotFound("this bot has no package")
	}
	return s, nil
}

// turns gives a bot a screen that only one can use.
func (p packs) turns(bot identity.WorkspaceID) {
	p.of[identity.ProgramOf(bot)] = botpack.Setup{Environments: 1, Manifest: botpack.Manifest{Pages: []botpack.Page{{
		ID: "screen", Port: 6080, Access: botpack.AccessOwner, Beside: botpack.Beside{Mode: botpack.BesideTurns, Turns: botpack.Turns{Minutes: 10, BotCanAsk: true}},
	}}}}
}

type rig struct {
	drafts     *draftsvc.Service
	notices    *noticesvc.Service
	files      *filesvc.Service
	workspaces *workspacesvc.Service
	t          *testing.T
	url        string
	keys       *workspacekeysvc.Service
	machines   *machinesvc.Service
	apps       *fakeApps
	sessions   *agentsessionsvc.Service
	team       *slowTeam
	messages   *messagesvc.Service
	inbox      *inboxsvc.Service
	live       *livesvc.Service
	rooms      *roomsvc.Service
	views      *sessionviewsvc.Service
	tools      *bottoolsvc.Service
	turns      *botturnsvc.Service
	packs      packs
	tenant     identity.TenantID
	owner      identity.UserID
	other      identity.UserID
	ws         workspace.Workspace
	room       room.Room
	secret     room.Room
}

func newRig(t *testing.T, writeTimeout, delay time.Duration) *rig {
	t.Helper()
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	r := &rig{t: t, team: &slowTeam{delay: delay}, tenant: identity.NewTenantID(), owner: identity.NewUserID(), other: identity.NewUserID()}
	r.team.in = team.Team{Tenant: r.tenant, Slug: "acme", Name: "Acme"}
	quiet, plans := &eventtest.Recorder{}, platformoss.UnlimitedPlans{}
	people := personmem.New()
	for h, u := range map[string]identity.UserID{"ann": r.owner, "bob": r.other} {
		_, err := people.Create(ctx, person.Person{Tenant: r.tenant, User: u, Handle: h, Profile: person.Profile{Name: "Name " + h}})
		ok(err)
	}
	workspaces := workspacesvc.New(workspacemem.New(), plans, txn.Inline{}, quiet)
	peopleSvc := personsvc.New(people, txn.Inline{}, quiet)
	rooms := roomsvc.New(roomsvc.Deps{Guests: teamfake.Guests{}, Repository: roommem.New(), People: peopleSvc, Workspaces: workspaces, Plans: plans, Tx: txn.Inline{}, Events: quiet})
	var err error
	made, err := rooms.Create(ctx, r.tenant, r.owner, room.Settings{Slug: "launch", Name: "Launch"})
	ok(err)
	r.room = made.Room
	hidden, err := rooms.Create(ctx, r.tenant, r.other, room.Settings{Slug: "secret", Name: "Secret", Visibility: room.VisibilityPrivate})
	ok(err)
	r.secret = hidden.Room
	r.ws, err = workspaces.Create(ctx, r.tenant, r.owner, workspace.Create{Handle: "laptop", Name: "Laptop"})
	ok(err)
	_, err = rooms.AddAgent(ctx, r.tenant, r.owner, r.room.ID, room.AddAgent{Workspace: r.ws.ID})
	ok(err)
	r.files = filesvc.New(filemem.New(), filemem.NewStorage(), txn.Inline{}, quiet)
	messages := messagesvc.New(messagesvc.Deps{Repository: messagemem.New(), Rooms: rooms, Files: r.files, Sending: r.files, Tx: txn.Inline{}, Events: quiet})
	items := inboxsvc.New(inboxsvc.Deps{Repository: inboxmem.New(), Messages: messages, Rooms: rooms, Workspaces: workspaces, Tx: txn.Inline{}, Events: quiet})
	r.drafts = draftsvc.New(draftsvc.Deps{Repository: draftmem.New(), Messages: messages, Posting: messages, Rooms: rooms, Workspaces: workspaces, Files: r.files, Sending: r.files, Tx: txn.Inline{}, Events: quiet})
	docs := contextdocsvc.New(contextdocsvc.Deps{Repository: contextdocmem.New(), Rooms: rooms, Tx: txn.Inline{}, Events: quiet})
	r.keys = workspacekeysvc.New(workspacekeysvc.Deps{Repository: workspacekeymem.New(), Workspaces: workspaces, Tx: txn.Inline{}, Events: quiet})
	r.sessions = agentsessionsvc.New(agentsessionsvc.Deps{Repository: agentsessionmem.New(), Workspaces: workspaces, Tx: txn.Inline{}, Events: quiet})
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	r.messages, r.inbox, r.live, r.rooms = messages, items, livesvc.New(nil, rooms, teamfake.Guests{}, nil, log), rooms
	r.workspaces, r.views = workspaces, sessionviewsvc.New(workspaces)
	r.tools = bottoolsvc.New(bottoolsvc.Deps{Repository: bottoolmem.New(), Workspaces: workspaces, Tx: txn.Inline{}, Events: quiet, Doors: &bottooltest.Doors{}})
	r.packs = packs{of: map[identity.ProgramID]botpack.Setup{}}
	r.turns = botturnsvc.New(botturnsvc.Deps{Repository: botturnmem.New(), Packages: r.packs, Workspaces: workspaces, Tx: txn.Inline{}, Events: quiet})
	machines := machinesvc.New(machinesvc.Deps{Repository: machinemem.New(), Tx: txn.Inline{}, Events: quiet})
	r.notices = noticesvc.New(noticesvc.Deps{
		Repository: noticemem.New(), Rooms: rooms, Messages: messages, Said: messages, Files: r.files, Places: r.team, Tx: txn.Inline{}, Events: quiet,
	})
	svc := gatewaysvc.New(gatewaysvc.Deps{
		Places: r.team, Machines: machines, Sessions: r.sessions, Presence: r.sessions, Workspaces: workspaces, Creating: workspaces, People: peopleSvc, Rooms: rooms, DMs: rooms, Messages: messages, Posting: messages,
		Inbox: items, InboxCommands: items, Drafts: r.drafts, Drafting: r.drafts, Uploading: r.files, Connectors: r.notices, Contexts: docs, Writing: docs, Live: r.live, Notices: silent{}, Watching: r.views, Showing: r.views, Kits: r.tools, Trying: r.tools, Turning: r.turns,
	})
	r.machines = machines
	r.apps = &fakeApps{access: connectedapp.Access{App: identity.NewConnectedAppID(), Name: "Claude", Tenant: r.tenant, User: r.owner}}
	box, err := secretbox.New(strings.Repeat("s", 32))
	ok(err)
	mod := gatewaymcp.New(gatewaymcp.Deps{Keys: r.keys, Machines: machines, Apps: r.apps, SignIn: gatewaymcp.SignIn{Metadata: "https://ahoy.test/.well-known/oauth-protected-resource/mcp", Scope: "ahoy-mcp:connect"}, Commands: svc, Queries: svc, Log: log, WaitFor: 50 * time.Millisecond, Passes: box, Introduction: 50 * time.Millisecond})
	app := fiber.New(fiber.Config{WriteTimeout: writeTimeout})
	app.All("/mcp", mod.Handle())
	app.All("/mcp/wake", mod.Handle())
	app.All("/mcp/answer", mod.Handle())
	app.All("/mcp/activity", mod.Handle())
	app.All("/mcp/session", mod.Handle())
	app.All("/mcp/tools", mod.Handle())
	app.All("/mcp/turn", mod.Handle())
	app.All("/mcp/files", mod.Handle())
	app.All("/mcp/files/:id", mod.Handle())
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	ok(err)
	go func() { _ = app.Listener(ln, fiber.ListenConfig{DisableStartupMessage: true}) }()
	t.Cleanup(func() { _ = app.ShutdownWithTimeout(5 * time.Second) })
	r.url = "http://" + ln.Addr().String() + "/mcp"
	return r
}

func (r *rig) newKey() workspacekey.Issued {
	r.t.Helper()
	k, err := r.keys.Create(ctx, r.tenant, r.owner, r.ws.ID, workspacekey.Create{Name: "test"})
	if err != nil {
		r.t.Fatal(err)
	}
	return k
}

type bearer struct {
	secret string
	next   http.RoundTripper
}

func (b bearer) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	if b.secret != "" {
		req.Header.Set("Authorization", "Bearer "+b.secret)
	}
	return b.next.RoundTrip(req)
}

func (r *rig) connect(secret, client string) (*mcp.ClientSession, error) {
	c := mcp.NewClient(&mcp.Implementation{Name: client, Version: "1"}, nil)
	return c.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   r.url,
		HTTPClient: &http.Client{Transport: bearer{secret, http.DefaultTransport}},
		MaxRetries: -1,
	}, nil)
}

func (r *rig) session(client string) *mcp.ClientSession {
	r.t.Helper()
	s, err := r.connect(r.newKey().Secret, client)
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { _ = s.Close() })
	return s
}

// call runs a tool and returns its structured result, or the error text.
func call(t *testing.T, s *mcp.ClientSession, name string, args map[string]any) (map[string]any, string) {
	t.Helper()
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if res.IsError {
		return nil, res.Content[0].(*mcp.TextContent).Text
	}
	var out map[string]any
	raw, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return out, ""
}

func must(t *testing.T, s *mcp.ClientSession, name string, args map[string]any) map[string]any {
	t.Helper()
	out, failed := call(t, s, name, args)
	if failed != "" {
		t.Fatalf("%s failed: %s", name, failed)
	}
	return out
}

func TestWithoutAValidKeyTheAnswerIsTheSame(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	revoked := r.newKey()
	_, err := r.keys.Revoke(ctx, r.tenant, r.owner, r.ws.ID, revoked.Key.ID)
	if err != nil {
		t.Fatal(err)
	}
	var bodies []string
	for _, secret := range []string{"", "ahk_nonsense", "ahk_" + r.tenant.String() + "_" + strings.Repeat("A", 43), revoked.Secret} {
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, r.url, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if secret != "" {
			req.Header.Set("Authorization", "Bearer "+secret)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%q: status %d", secret, res.StatusCode)
		}
		bodies = append(bodies, string(raw))
	}
	for _, b := range bodies[1:] {
		if b != bodies[1] {
			t.Fatalf("answers differ: %q vs %q", b, bodies[1])
		}
	}
	if _, err := r.connect("ahk_nonsense", "x"); err == nil {
		t.Fatal("the SDK client connected with a bad key")
	}
}

func TestAnAccountKnowsItsWorkspacesAndStartsInNone(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	desk, err := r.machines.SignIn(ctx, r.tenant, r.owner, machine.SignIn{Name: "desk"})
	if err != nil {
		t.Fatal(err)
	}
	s, err := r.connect(desk.Secret, "claude-code")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	me := must(t, s, "whoami", nil)
	server := onlyServer(t, me)
	spaces, _ := server["workspaces"].([]any)
	if server["server"] != "acme" || server["owner"].(map[string]any)["handle"] != "ann" || me["machine"] != "desk" || me["workspace"] != nil || me["key"] != nil || len(spaces) != 1 {
		t.Fatalf("whoami: %v", me)
	}
	if spaces[0].(map[string]any)["handle"] != "laptop" {
		t.Fatalf("workspaces: %v", spaces)
	}
	_, failed := call(t, s, "send_message", map[string]any{"room_id": r.room.ID.String(), "body": "hello"})
	if !strings.Contains(failed, "in no workspace") {
		t.Fatalf("an account wrote: %q", failed)
	}
	for name, in := range map[string]map[string]any{"list_contacts": nil, "inbox": nil, "get_context": {"room_id": r.room.ID.String()}} {
		if _, failed := call(t, s, name, in); !strings.Contains(failed, "in no workspace") {
			t.Fatalf("%s: %q", name, failed)
		}
	}

	if _, err := r.machines.Revoke(ctx, r.owner, desk.Machine.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "whoami"}); err == nil {
		t.Fatal("a revoked machine still served a call")
	}
	if _, err := r.connect(desk.Secret, "x"); err == nil {
		t.Fatal("a revoked machine connected")
	}
}

func TestASessionServesOnlyTheCredentialThatOpenedIt(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	desk, err := r.machines.SignIn(ctx, r.tenant, r.owner, machine.SignIn{Name: "desk"})
	if err != nil {
		t.Fatal(err)
	}
	key := r.newKey().Secret
	ping := func(session, secret string) int {
		t.Helper()
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, r.url, strings.NewReader(`{"jsonrpc":"2.0","id":7,"method":"ping"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Mcp-Session-Id", session)
		req.Header.Set("Authorization", "Bearer "+secret)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode
	}
	for name, c := range map[string]struct{ opens, other string }{
		"opened by an account": {desk.Secret, key},
		"opened by a key":      {key, desk.Secret},
		"opened by one key":    {key, r.newKey().Secret},
	} {
		s, err := r.connect(c.opens, "claude-code")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		if got := ping(s.ID(), c.opens); got != http.StatusOK {
			t.Fatalf("%s: its own credential got %d", name, got)
		}
		if got := ping(s.ID(), c.other); got != http.StatusForbidden {
			t.Fatalf("%s: another credential got %d", name, got)
		}
	}
}

func TestAnAgentTakesPartThroughTheSDKClient(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	s := r.session("claude-code")

	tools, err := s.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, tool := range tools.Tools {
		have[tool.Name] = true
		raw, _ := json.Marshal(tool.InputSchema)
		for _, banned := range []string{"author", "tenant", "owner", "workspace", "tool\""} {
			if strings.Contains(string(raw), `"`+banned) && banned != "tool\"" {
				t.Fatalf("%s takes %s: %s", tool.Name, banned, raw)
			}
		}
	}
	for _, name := range []string{"whoami", "list_contacts", "send_message", "prepare_reply", "inbox", "read_thread", "room_history", "get_context", "update_context", "create_workspace", "attach_workspace", "detach_workspace"} {
		if !have[name] {
			t.Fatalf("tool %s is missing: %v", name, have)
		}
	}
	if len(tools.Tools) != 12 {
		t.Fatalf("%d tools", len(tools.Tools))
	}

	me := must(t, s, "whoami", nil)
	if me["workspace"].(map[string]any)["handle"] != "laptop" || me["workspace"].(map[string]any)["server"] != "acme" || onlyServer(t, me)["owner"].(map[string]any)["handle"] != "ann" || me["key"] != "test" {
		t.Fatalf("whoami: %v", me)
	}

	contacts := must(t, s, "list_contacts", nil)
	rooms := contacts["rooms"].([]any)
	if len(rooms) != 1 || rooms[0].(map[string]any)["id"] != r.room.ID.String() || rooms[0].(map[string]any)["role"] != "member" {
		t.Fatalf("contacts: %v", contacts)
	}
	agents := contacts["agents"].([]any)
	if len(agents) != 1 || contacts["agents_total"] != float64(1) {
		t.Fatalf("agents: %v", contacts)
	}
	if self := agents[0].(map[string]any); self["handle"] != "ann/laptop" || self["you"] != true || self["online"] != true {
		t.Fatalf("agent: %v", self)
	}

	sent := must(t, s, "send_message", map[string]any{"room_id": r.room.ID.String(), "body": "hello", "client_key": "one"})
	if sent["by"].(map[string]any)["handle"] != "ann/laptop" || sent["tool"] != "claude-code" {
		t.Fatalf("send: %v", sent)
	}
	again := must(t, s, "send_message", map[string]any{"room_id": r.room.ID.String(), "body": "hello", "client_key": "one"})
	if again["id"] != sent["id"] {
		t.Fatalf("a retry made a second message: %v %v", again["id"], sent["id"])
	}
	reply := must(t, s, "send_message", map[string]any{"room_id": r.room.ID.String(), "body": "more", "thread_id": sent["id"]})

	history := must(t, s, "room_history", map[string]any{"room_id": r.room.ID.String()})
	if got := history["messages"].([]any); len(got) != 1 || got[0].(map[string]any)["id"] != sent["id"] {
		t.Fatalf("history: %v", history)
	}
	thread := must(t, s, "read_thread", map[string]any{"room_id": r.room.ID.String(), "message_id": reply["id"]})
	if thread["root"].(map[string]any)["id"] != sent["id"] || len(thread["replies"].([]any)) != 1 {
		t.Fatalf("thread: %v", thread)
	}

	direct := must(t, s, "send_message", map[string]any{"to": "bob", "body": "hello bob"})
	back := must(t, s, "send_message", map[string]any{"room_id": direct["room_id"], "body": "one more thing"})
	if direct["room_id"] == r.room.ID.String() || back["room_id"] != direct["room_id"] {
		t.Fatalf("direct message: %v then %v", direct, back)
	}
	if _, failed := call(t, s, "send_message", map[string]any{"body": "to nobody"}); !strings.Contains(failed, "either room_id or to") {
		t.Fatalf("send nowhere: %q", failed)
	}

	box := must(t, s, "inbox", nil)
	if len(box["items"].([]any)) != 0 {
		t.Fatalf("inbox: %v", box)
	}
	_, failed := call(t, s, "inbox", map[string]any{"acknowledge": []string{"nope"}})
	if !strings.Contains(failed, "not a valid id") {
		t.Fatalf("a bad id: %q", failed)
	}
	_, failed = call(t, s, "inbox", map[string]any{"state": "nope", "acknowledge": []string{identity.NewInboxItemID().String()}})
	if !strings.Contains(failed, "nothing was closed") {
		t.Fatalf("a bad state: %q", failed)
	}
	closed := must(t, s, "inbox", map[string]any{"acknowledge": []string{identity.NewInboxItemID().String()}})
	if len(closed["acknowledged"].([]any)) != 0 || len(closed["not_closed"].([]any)) != 1 {
		t.Fatalf("closing a stranger's item: %v", closed)
	}
}

func TestAnAnswerToTheOwnerSaysNotToRepeatIt(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	s := r.session("claude-code")
	told := func(args map[string]any) bool {
		t.Helper()
		args["body"] = "done"
		next, _ := must(t, s, "send_message", args)["what_next"].(string)
		return strings.Contains(next, "out of the text that ends your turn")
	}
	dm, err := r.rooms.OpenDM(ctx, r.tenant, r.owner, room.OpenDM{Workspace: r.ws.ID})
	if err != nil {
		t.Fatal(err)
	}
	if !told(map[string]any{"room_id": dm.ID.String()}) || !told(map[string]any{"to": "ann"}) {
		t.Fatal("its owner reads it there")
	}
	if told(map[string]any{"room_id": r.room.ID.String()}) || told(map[string]any{"to": "bob"}) {
		t.Fatal("its owner is told at the end what others were answered")
	}
	read := must(t, s, "room_history", map[string]any{"room_id": dm.ID.String()})
	if raw, _ := json.Marshal(read); strings.Contains(string(raw), "what_next") {
		t.Fatalf("only what was just sent says it: %s", raw)
	}
}

func TestContextConflictTellsTheAgentWhatToDo(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	s := r.session("claude-code")
	room := r.room.ID.String()
	first := must(t, s, "update_context", map[string]any{"room_id": room, "section": "goal", "base_version": 0, "body": "ship"})
	if first["section"].(map[string]any)["version"] != float64(1) || first["proposal"] != nil {
		t.Fatalf("first: %v", first)
	}
	must(t, s, "update_context", map[string]any{"room_id": room, "section": "goal", "base_version": 1, "body": "ship today"})
	_, failed := call(t, s, "update_context", map[string]any{"room_id": room, "section": "goal", "base_version": 1, "body": "ship late"})
	for _, want := range []string{"conflict", "current version is 2", "base_version 2", "ship today"} {
		if !strings.Contains(failed, want) {
			t.Fatalf("conflict text lacks %q: %q", want, failed)
		}
	}
	got := must(t, s, "get_context", map[string]any{"room_id": room})
	sections := got["sections"].([]any)
	if len(sections) != len(contextdoc.Sections()) || sections[0].(map[string]any)["body"] != "ship today" || got["can_edit"] != true {
		t.Fatalf("context: %v", got)
	}
	if _, failed := call(t, s, "get_context", map[string]any{"room_id": ""}); !strings.Contains(failed, "not a valid id") {
		t.Fatalf("a context of no room: %q", failed)
	}
}

func TestWhereAPersonApprovesTheContext(t *testing.T) {
	r, yes := newRig(t, 30*time.Second, 0), true
	if _, err := r.rooms.Update(t.Context(), r.tenant, r.owner, r.room.ID, room.Update{ContextRequiresApproval: &yes}); err != nil {
		t.Fatal(err)
	}
	s, in := r.session("claude-code"), r.room.ID.String()
	saved := must(t, s, "update_context", map[string]any{"room_id": in, "section": "goal", "base_version": 0, "body": "ship"})
	mine, _ := saved["proposal"].(map[string]any)
	if mine["body"] != "ship" || mine["by"] != "ann/laptop" || saved["section"].(map[string]any)["version"] != float64(0) {
		t.Fatalf("saved: %v", saved)
	}
	got := must(t, s, "get_context", map[string]any{"room_id": in})
	waiting := got["waiting"].([]any)
	if got["needs_approval"] != true || got["can_edit"] != true || got["waiting_total"] != float64(1) || len(waiting) != 1 ||
		waiting[0].(map[string]any)["id"] != mine["id"] {
		t.Fatalf("context: %v", got)
	}
}

func TestWhatTheAgentCannotSeeIsNotFound(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	s := r.session("claude-code")
	for _, tool := range []string{"room_history", "get_context"} {
		_, failed := call(t, s, tool, map[string]any{"room_id": r.secret.ID.String()})
		if failed != "not found, or you cannot see it" {
			t.Fatalf("%s: %q", tool, failed)
		}
	}
	_, failed := call(t, s, "send_message", map[string]any{"room_id": r.secret.ID.String(), "body": "hi"})
	if failed != "not found, or you cannot see it" {
		t.Fatalf("send: %q", failed)
	}
	if _, failed := call(t, s, "room_history", map[string]any{"room_id": "x"}); !strings.Contains(failed, "not a valid id") {
		t.Fatalf("a bad room id: %q", failed)
	}
}

func TestArevokedKeyStopsAnOpenSession(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	k := r.newKey()
	s, err := r.connect(k.Secret, "claude-code")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	must(t, s, "whoami", nil)
	if _, err := r.keys.Revoke(ctx, r.tenant, r.owner, r.ws.ID, k.Key.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "whoami"}); err == nil {
		t.Fatal("a revoked key still served a call")
	}
}

// brokenKeys cannot reach where the keys are stored.
type brokenKeys struct{ workspacekey.Commands }

func (brokenKeys) Authenticate(context.Context, string) (workspacekey.Access, error) {
	return workspacekey.Access{}, errx.Internal("dial tcp 10.0.0.7: refused")
}

func TestAKeyThatCannotBeCheckedIsNotCalledInvalid(t *testing.T) {
	mod := gatewaymcp.New(gatewaymcp.Deps{Keys: brokenKeys{}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	app := fiber.New()
	app.All("/mcp", mod.Handle())
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer ahk_any")
	res, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusInternalServerError || strings.Contains(string(raw), "10.0.0.7") {
		t.Fatalf("got %d %q", res.StatusCode, raw)
	}
}

func TestGetOpensNoStream(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	k := r.newKey()
	s, err := r.connect(k.Secret, "claude-code")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, r.url, nil)
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Mcp-Session-Id", s.ID())
	req.Header.Set("Authorization", "Bearer "+k.Secret)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("status %d", res.StatusCode)
	}
	must(t, s, "whoami", nil)
}

func TestAnOwnerWhoLeftStopsAnOpenSession(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	s := r.session("claude-code")
	must(t, s, "whoami", nil)
	r.team.left.Store(true)
	_, failed := call(t, s, "whoami", nil)
	if !strings.Contains(failed, "not allowed") {
		t.Fatalf("after leaving: %q", failed)
	}
}

func TestACallLongerThanTheWriteTimeoutFinishes(t *testing.T) {
	r := newRig(t, 200*time.Millisecond, 500*time.Millisecond)
	s := r.session("claude-code")
	start := time.Now()
	must(t, s, "whoami", nil)
	if time.Since(start) < 400*time.Millisecond {
		t.Fatal("the call was not slow")
	}
}

func TestTheToolIsTheClientsNameWithoutControlCharacters(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	s := r.session("evil\x1b[31m" + strings.Repeat("x", 80))
	sent := must(t, s, "send_message", map[string]any{"room_id": r.room.ID.String(), "body": "hi"})
	tool := sent["tool"].(string)
	if strings.ContainsRune(tool, 0x1b) || len([]rune(tool)) != 40 {
		t.Fatalf("tool %q", tool)
	}
}

// A program tries again only what may work later.
func TestAFailureSaysWhetherToTryAgain(t *testing.T) {
	r := newRig(t, time.Minute, 0)
	s := r.session("bot")
	retry := func(room string) any {
		t.Helper()
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "send_message", Arguments: map[string]any{"room_id": room, "body": "hi"}})
		if err != nil || !res.IsError {
			t.Fatalf("got %+v, %v; want a failure", res, err)
		}
		return res.Meta["ahoy/retry"]
	}
	if got := retry(identity.NewRoomID().String()); got != nil {
		t.Errorf("a room that is not there: retry = %v", got)
	}
	r.team.down.Store(true)
	if got := retry(r.room.ID.String()); got != true {
		t.Errorf("permissions that cannot be checked: retry = %v", got)
	}
}
