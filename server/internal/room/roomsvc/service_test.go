package roomsvc_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/person/adapters/personmem"
	"github.com/ahoy-network/ahoy/server/internal/person/personsvc"
	"github.com/ahoy-network/ahoy/server/internal/platform"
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

var (
	ctx = context.Background()
	at  = time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
)

type denyPlans struct{ platformoss.UnlimitedPlans }

func (denyPlans) Allow(context.Context, identity.TenantID, platform.Resource, int) error {
	return errx.Business("room limit reached")
}

// world is a team where every user is called after the role they play.
type world struct {
	t          *testing.T
	svc        *roomsvc.Service
	repo       *roommem.Repository
	workspaces *workspacesvc.Service
	team       *teamfake.Directory
	events     *eventtest.Recorder
	tenant     identity.TenantID
	users      map[string]identity.UserID
}

func newWorld(t *testing.T, plans platform.Plans, handles ...string) *world {
	t.Helper()
	w := &world{t: t, repo: roommem.New(), events: &eventtest.Recorder{}, tenant: identity.NewTenantID(), users: map[string]identity.UserID{}}
	people := personmem.New()
	var members []identity.UserID
	for _, h := range handles {
		w.users[h] = identity.NewUserID()
		members = append(members, w.users[h])
		if _, err := people.Create(ctx, person.Person{Tenant: w.tenant, User: w.users[h], Handle: h, Profile: person.Profile{Name: "Name " + h}}); err != nil {
			t.Fatal(err)
		}
	}
	quiet := &eventtest.Recorder{}
	w.workspaces = workspacesvc.New(workspacemem.New(), platformoss.UnlimitedPlans{}, txn.Inline{}, quiet)
	w.team = teamfake.New(members...)
	w.svc = roomsvc.New(roomsvc.Deps{
		Repository: w.repo, People: personsvc.New(people, txn.Inline{}, quiet), Workspaces: w.workspaces,
		Team: w.team, Guests: w.team, Invitations: w.team, Plans: plans, Tx: txn.Inline{}, Events: w.events,
	}).WithClock(func() time.Time { return at })
	return w
}

func (w *world) ok(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

// agent creates a private workspace: only whoever shares a room with it reaches it.
func (w *world) agent(owner string) identity.WorkspaceID {
	return w.workspace(owner, workspace.VisibilityPrivate)
}

func (w *world) workspace(owner string, v workspace.Visibility) identity.WorkspaceID {
	w.t.Helper()
	ws, err := w.workspaces.Create(ctx, w.tenant, w.users[owner], workspace.Create{Handle: "bot-" + identity.NewEventID().String()[:8], Name: "Bot", Visibility: v})
	w.ok(err)
	return ws.ID
}

func (w *world) member(id identity.RoomID, handle string) room.Member {
	w.t.Helper()
	m, err := w.repo.FindPerson(ctx, w.tenant, id, w.users[handle])
	w.ok(err)
	return m
}

func (w *world) types() []string {
	var out []string
	for _, e := range w.events.Events() {
		out = append(out, e.Type)
	}
	return out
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

var everyone = []string{"owner", "admin", "member", "observer", "outsider", "target", "newcomer"}

// room creates one where owner, admin, member, observer and target have the
// role their name says (target is a member).
func (w *world) room(v room.Visibility) room.View {
	w.t.Helper()
	view, err := w.svc.Create(ctx, w.tenant, w.users["owner"], room.Settings{Slug: "launch", Name: "Launch", Visibility: v})
	w.ok(err)
	for handle, role := range map[string]room.Role{"admin": room.RoleAdmin, "member": room.RoleMember, "observer": room.RoleObserver, "target": room.RoleMember} {
		_, err := w.svc.AddPerson(ctx, w.tenant, w.users["owner"], view.ID, room.AddPerson{User: w.users[handle], Role: role})
		w.ok(err)
	}
	return view
}

// TestRoleMatrix runs every use case as every role, in a fresh room each time.
// The columns are who acts; the cell is the error code, empty when allowed.
func TestRoleMatrix(t *testing.T) {
	const (
		yes = ""
		no  = "FORBIDDEN"
		nf  = "NOT_FOUND"
		cf  = "CONFLICT"
	)
	actors := []string{"owner", "admin", "member", "observer", "outsider (team room)", "outsider (private room)"}
	name := "New name"
	for _, tc := range []struct {
		action string
		run    func(w *world, me identity.UserID, id identity.RoomID) error
		want   [6]string
	}{
		{"get", func(w *world, me identity.UserID, id identity.RoomID) error {
			_, err := w.svc.Get(ctx, w.tenant, me, id)
			return err
		}, [6]string{yes, yes, yes, yes, yes, nf}},
		{"list members", func(w *world, me identity.UserID, id identity.RoomID) error {
			_, err := w.svc.Members(ctx, w.tenant, me, id, query.Pagination{})
			return err
		}, [6]string{yes, yes, yes, yes, yes, nf}},
		{"join (by invitation)", func(w *world, me identity.UserID, id identity.RoomID) error {
			_, err := w.svc.Join(ctx, w.tenant, me, id)
			return err
		}, [6]string{yes, yes, yes, yes, no, nf}},
		{"add own agent", func(w *world, me identity.UserID, id identity.RoomID) error {
			ws, err := w.workspaces.Create(ctx, w.tenant, me, workspace.Create{Handle: "mine", Name: "Mine"})
			w.ok(err)
			_, err = w.svc.AddAgent(ctx, w.tenant, me, id, room.AddAgent{Workspace: ws.ID})
			return err
		}, [6]string{yes, yes, yes, no, no, nf}},
		{"update", func(w *world, me identity.UserID, id identity.RoomID) error {
			_, err := w.svc.Update(ctx, w.tenant, me, id, room.Update{Name: &name})
			return err
		}, [6]string{yes, yes, no, no, no, nf}},
		{"add person", func(w *world, me identity.UserID, id identity.RoomID) error {
			_, err := w.svc.AddPerson(ctx, w.tenant, me, id, room.AddPerson{User: w.users["newcomer"]})
			return err
		}, [6]string{yes, yes, no, no, no, nf}},
		{"change role", func(w *world, me identity.UserID, id identity.RoomID) error {
			_, err := w.svc.ChangeRole(ctx, w.tenant, me, id, w.member(id, "target").ID, room.ChangeRole{Role: room.RoleObserver})
			return err
		}, [6]string{yes, yes, no, no, no, nf}},
		{"remove someone", func(w *world, me identity.UserID, id identity.RoomID) error {
			return w.svc.RemoveMember(ctx, w.tenant, me, id, w.member(id, "target").ID)
		}, [6]string{yes, yes, no, no, no, nf}},
		{"remove the owner", func(w *world, me identity.UserID, id identity.RoomID) error {
			return w.svc.RemoveMember(ctx, w.tenant, me, id, w.member(id, "owner").ID)
		}, [6]string{cf, cf, no, no, no, nf}},
		{"change the owner's role", func(w *world, me identity.UserID, id identity.RoomID) error {
			_, err := w.svc.ChangeRole(ctx, w.tenant, me, id, w.member(id, "owner").ID, room.ChangeRole{Role: room.RoleMember})
			return err
		}, [6]string{cf, cf, no, no, no, nf}},
		{"leave", func(w *world, me identity.UserID, id identity.RoomID) error {
			return w.svc.Leave(ctx, w.tenant, me, id)
		}, [6]string{cf, yes, yes, yes, no, nf}},
		{"transfer", func(w *world, me identity.UserID, id identity.RoomID) error {
			_, err := w.svc.Transfer(ctx, w.tenant, me, id, w.member(id, "target").ID)
			return err
		}, [6]string{yes, no, no, no, no, nf}},
		{"delete", func(w *world, me identity.UserID, id identity.RoomID) error {
			return w.svc.Delete(ctx, w.tenant, me, id)
		}, [6]string{yes, no, no, no, no, nf}},
	} {
		for i, actor := range actors {
			t.Run(tc.action+"/"+actor, func(t *testing.T) {
				w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
				visibility, handle := room.VisibilityTeam, actor
				if i >= 4 {
					handle = "outsider"
				}
				if i == 5 {
					visibility = room.VisibilityPrivate
				}
				v := w.room(visibility)
				before := len(w.types())
				err := tc.run(w, w.users[handle], v.ID)
				if code(err) != tc.want[i] {
					t.Fatalf("got %q, want %q", code(err), tc.want[i])
				}
				if err != nil && len(w.types()) != before {
					t.Fatalf("a refused action published %v", w.types()[before:])
				}
			})
		}
	}
}

func TestCreateMakesTheCallerOwner(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, "owner")
	v, err := w.svc.Create(ctx, w.tenant, w.users["owner"], room.Settings{Slug: "launch", Name: " Launch "})
	w.ok(err)
	if v.Role != room.RoleOwner || v.Name != "Launch" || v.People != 1 || v.Visibility != room.VisibilityPrivate || v.JoinPolicy != room.JoinInvite {
		t.Fatalf("view: %+v", v)
	}
	if got := w.types(); !slices.Equal(got, []string{room.EventCreated}) {
		t.Fatalf("events: %v", got)
	}
	if _, err := w.svc.Create(ctx, w.tenant, w.users["owner"], room.Settings{Slug: "launch", Name: "x"}); code(err) != "CONFLICT" {
		t.Fatalf("same slug: %v", err)
	}
}

func TestCreateRespectsThePlan(t *testing.T) {
	w := newWorld(t, denyPlans{}, "owner")
	_, err := w.svc.Create(ctx, w.tenant, w.users["owner"], room.Settings{Slug: "launch", Name: "Launch"})
	var ex *errx.Error
	if !errors.As(err, &ex) || ex.Type != errx.TypeBusiness {
		t.Fatalf("want Business, got %v", err)
	}
}

func TestJoinAnOpenRoom(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	v := w.room(room.VisibilityTeam)
	open := room.JoinOpen
	_, err := w.svc.Update(ctx, w.tenant, w.users["owner"], v.ID, room.Update{JoinPolicy: &open})
	w.ok(err)
	before := len(w.types())
	for range 2 { // the second is a no-op
		got, err := w.svc.Join(ctx, w.tenant, w.users["outsider"], v.ID)
		w.ok(err)
		if got.Role != room.RoleMember || got.People != 6 {
			t.Fatalf("joined: %+v", got)
		}
	}
	if got := w.types()[before:]; !slices.Equal(got, []string{room.EventMemberAdded}) {
		t.Fatalf("events: %v", got)
	}
}

func TestLeavingTakesTheAgentsAlong(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	v := w.room(room.VisibilityPrivate)
	for _, handle := range []string{"member", "member", "admin"} {
		_, err := w.svc.AddAgent(ctx, w.tenant, w.users[handle], v.ID, room.AddAgent{Workspace: w.agent(handle)})
		w.ok(err)
	}
	before := len(w.types())
	w.ok(w.svc.Leave(ctx, w.tenant, w.users["member"], v.ID))
	got, err := w.svc.Get(ctx, w.tenant, w.users["owner"], v.ID)
	w.ok(err)
	if got.People != 4 || got.Agents != 1 {
		t.Fatalf("left behind: %+v", got)
	}
	if got := w.types()[before:]; !slices.Equal(got, []string{room.EventMemberRemoved, room.EventMemberRemoved, room.EventMemberRemoved}) {
		t.Fatalf("events: %v", got)
	}
}

func TestAgents(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	v := w.room(room.VisibilityPrivate)
	me := w.users["member"]
	if _, err := w.svc.AddAgent(ctx, w.tenant, w.users["owner"], v.ID, room.AddAgent{Workspace: w.agent("member")}); code(err) != "NOT_FOUND" {
		t.Fatalf("not even the owner brings someone else's agent: %v", err)
	}
	a, err := w.svc.AddAgent(ctx, w.tenant, me, v.ID, room.AddAgent{Workspace: w.agent("member")})
	w.ok(err)
	if a.EffectiveRole() != room.RoleMember || a.Name != "Bot" || a.Handle[:7] != "member/" {
		t.Fatalf("agent: %+v", a)
	}
	if _, err := w.svc.ChangeRole(ctx, w.tenant, w.users["owner"], v.ID, a.ID, room.ChangeRole{Role: room.RoleAdmin}); code(err) != "VALIDATION" {
		t.Fatalf("an agent cannot run the room: %v", err)
	}
	if _, err := w.svc.Transfer(ctx, w.tenant, w.users["owner"], v.ID, a.ID); code(err) != "VALIDATION" {
		t.Fatalf("an agent cannot own the room: %v", err)
	}
	_, err = w.svc.ChangeRole(ctx, w.tenant, w.users["owner"], v.ID, w.member(v.ID, "member").ID, room.ChangeRole{Role: room.RoleObserver})
	w.ok(err)
	members, err := w.svc.Members(ctx, w.tenant, me, v.ID, query.Pagination{})
	w.ok(err)
	last := members.Items[len(members.Items)-1]
	if last.ID != a.ID || last.Role != room.RoleMember || last.EffectiveRole() != room.RoleObserver {
		t.Fatalf("an agent never has more power than its owner: %+v", last)
	}
	w.ok(w.svc.RemoveMember(ctx, w.tenant, me, v.ID, a.ID)) // one's own, whatever the role
}

func TestOnlyItsOwnerDecidesWhatReachesAnAgent(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	v := w.room(room.VisibilityTeam)
	a, err := w.svc.AddAgent(ctx, w.tenant, w.users["member"], v.ID, room.AddAgent{Workspace: w.agent("member")})
	w.ok(err)
	change := func(who string, member identity.MemberID, hears room.Hears) (room.Profile, error) {
		return w.svc.ChangeHears(ctx, w.tenant, w.users[who], v.ID, member, room.ChangeHears{Hears: hears})
	}
	if _, err := change("owner", a.ID, room.HearsAll); code(err) != "FORBIDDEN" {
		t.Fatalf("who manages the channel: %v", err)
	}
	if _, err := change("member", w.member(v.ID, "member").ID, room.HearsAll); code(err) != "VALIDATION" {
		t.Fatalf("a person: %v", err)
	}
	if _, err := change("member", a.ID, "loud"); code(err) != "VALIDATION" {
		t.Fatalf("a rule that does not exist: %v", err)
	}
	if got, err := change("member", a.ID, room.HearsAll); err != nil || got.Hears != room.HearsAll || got.Name == "" {
		t.Fatalf("its owner: %+v %v", got, err)
	}
}

func TestOnlyItsOwnerLetsAnAgentWriteWithoutReview(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	v := w.room(room.VisibilityTeam)
	bot, me := w.agent("member"), w.users["member"]
	_, err := w.svc.AddAgent(ctx, w.tenant, me, v.ID, room.AddAgent{Workspace: bot})
	w.ok(err)
	dm, err := w.svc.OpenDM(ctx, w.tenant, w.users["owner"], room.OpenDM{Workspace: bot})
	w.ok(err)
	if err := w.svc.Trust(ctx, w.tenant, w.users["owner"], v.ID, bot, true); code(err) != "FORBIDDEN" {
		t.Fatalf("who manages the channel: %v", err)
	}
	if err := w.svc.Trust(ctx, w.tenant, me, v.ID, w.agent("member"), true); code(err) != "NOT_FOUND" {
		t.Fatalf("one that is not there: %v", err)
	}
	where := func(who string) []identity.RoomID {
		t.Helper()
		got, err := w.svc.Trusting(ctx, w.tenant, w.users[who], bot)
		w.ok(err)
		out := []identity.RoomID{}
		for _, x := range got {
			out = append(out, x.ID)
		}
		return out
	}
	w.ok(w.svc.Trust(ctx, w.tenant, me, v.ID, bot, true))
	before := len(w.types())
	w.ok(w.svc.Trust(ctx, w.tenant, me, v.ID, bot, true))
	if len(w.types()) != before {
		t.Error("saying it again changes nothing")
	}
	w.ok(w.svc.Trust(ctx, w.tenant, me, dm.ID, bot, true))
	if got := where("member"); len(got) != 2 {
		t.Fatalf("the channel and the direct message: %v", got)
	}
	if got := where("owner"); len(got) != 0 {
		t.Fatalf("it is told to its owner only: %v", got)
	}
	w.ok(w.svc.Trust(ctx, w.tenant, me, v.ID, bot, false))
	if got := where("member"); len(got) != 1 || got[0] != dm.ID {
		t.Fatalf("reviewed again in the channel: %v", got)
	}
}

func TestJoinedAgentListsTheRoomsOfThatAgentForItsOwner(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	v := w.room(room.VisibilityPrivate)
	bot := w.agent("member")
	_, err := w.svc.AddAgent(ctx, w.tenant, w.users["member"], v.ID, room.AddAgent{Workspace: bot})
	w.ok(err)
	_, err = w.svc.ChangeRole(ctx, w.tenant, w.users["owner"], v.ID, w.member(v.ID, "member").ID, room.ChangeRole{Role: room.RoleObserver})
	w.ok(err)

	got, err := w.svc.JoinedAgent(ctx, w.tenant, w.users["member"], bot)
	w.ok(err)
	if len(got) != 1 || got[0].Room != v.ID || got[0].EffectiveRole() != room.RoleObserver {
		t.Fatalf("the agent never has more than its owner: %+v", got)
	}
	if got, err = w.svc.JoinedAgent(ctx, w.tenant, w.users["outsider"], bot); err != nil || len(got) != 0 {
		t.Fatalf("someone else's agent is not found: %+v %v", got, err)
	}
	if got, err = w.svc.JoinedAgent(ctx, identity.NewTenantID(), w.users["member"], bot); err != nil || len(got) != 0 {
		t.Fatalf("another tenant: %+v %v", got, err)
	}
}

func TestTransferKeepsTheOldOwnerAsAdmin(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	v := w.room(room.VisibilityPrivate)
	got, err := w.svc.Transfer(ctx, w.tenant, w.users["owner"], v.ID, w.member(v.ID, "target").ID)
	w.ok(err)
	if got.Role != room.RoleAdmin || w.member(v.ID, "target").Role != room.RoleOwner {
		t.Fatalf("transferred: %+v", got)
	}
	target := w.users["target"]
	if _, err := w.svc.Transfer(ctx, w.tenant, target, v.ID, w.member(v.ID, "target").ID); code(err) != "VALIDATION" {
		t.Fatalf("to oneself: %v", err)
	}
}

func TestUpdateChecksTheResult(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	v := w.room(room.VisibilityPrivate)
	owner, open, same := w.users["owner"], room.JoinOpen, "Launch"
	if _, err := w.svc.Update(ctx, w.tenant, owner, v.ID, room.Update{JoinPolicy: &open}); code(err) != "VALIDATION" {
		t.Fatalf("a private room cannot be open: %v", err)
	}
	if _, err := w.svc.Update(ctx, w.tenant, owner, v.ID, room.Update{}); code(err) != "VALIDATION" {
		t.Fatalf("empty update: %v", err)
	}
	before := len(w.types())
	_, err := w.svc.Update(ctx, w.tenant, owner, v.ID, room.Update{Name: &same})
	w.ok(err)
	if len(w.types()) != before {
		t.Fatal("changing nothing must publish nothing")
	}
}

func TestAddPersonNeedsSomeoneOfTheTeam(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	v := w.room(room.VisibilityPrivate)
	for what, tc := range map[string]struct {
		input room.AddPerson
		want  string
	}{
		"unknown":    {room.AddPerson{User: identity.NewUserID()}, "NOT_FOUND"},
		"already in": {room.AddPerson{User: w.users["target"]}, "CONFLICT"},
		"as owner":   {room.AddPerson{User: w.users["newcomer"], Role: room.RoleOwner}, "VALIDATION"},
	} {
		if _, err := w.svc.AddPerson(ctx, w.tenant, w.users["owner"], v.ID, tc.input); code(err) != tc.want {
			t.Errorf("%s: got %v, want %s", what, err, tc.want)
		}
	}
}
