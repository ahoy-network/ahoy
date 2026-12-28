package roomsvc_test

import (
	"slices"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

func handles(v room.View) []string {
	var out []string
	for _, p := range v.With {
		out = append(out, p.Handle)
	}
	return out
}

func TestDMWithAPerson(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	member, target := w.users["member"], w.users["target"]
	v, err := w.svc.OpenDM(ctx, w.tenant, member, room.OpenDM{User: target})
	w.ok(err)
	if v.Kind != room.KindDM || v.People != 2 || !slices.Equal(handles(v), []string{"target"}) {
		t.Fatalf("opened: %+v", v)
	}
	if got := w.types(); !slices.Equal(got, []string{room.EventCreated, room.EventMemberAdded}) {
		t.Fatalf("events: %v", got)
	}
	same, err := w.svc.OpenDM(ctx, w.tenant, target, room.OpenDM{User: member})
	w.ok(err)
	if same.ID != v.ID || !slices.Equal(handles(same), []string{"member"}) || len(w.types()) != 2 {
		t.Fatalf("from the other side: %+v", same)
	}
	list, err := w.svc.List(ctx, w.tenant, target, room.Filter{Kind: room.KindDM}, query.Pagination{})
	w.ok(err)
	if len(list.Items) != 1 || !slices.Equal(handles(list.Items[0]), []string{"member"}) {
		t.Fatalf("listed: %+v", list)
	}
	if _, err := w.svc.Get(ctx, w.tenant, w.users["admin"], v.ID); code(err) != "NOT_FOUND" {
		t.Fatalf("from outside: %v", err)
	}
	for what, tc := range map[string]struct {
		input room.OpenDM
		want  string
	}{
		"oneself":       {room.OpenDM{User: member}, "VALIDATION"},
		"nobody":        {room.OpenDM{}, "VALIDATION"},
		"unknown":       {room.OpenDM{User: identity.NewUserID()}, "NOT_FOUND"},
		"unknown agent": {room.OpenDM{Workspace: identity.NewWorkspaceID()}, "NOT_FOUND"},
	} {
		if _, err := w.svc.OpenDM(ctx, w.tenant, member, tc.input); code(err) != tc.want {
			t.Errorf("%s: got %v, want %s", what, err, tc.want)
		}
	}
}

func TestDMWithAnAgent(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	bot, member, owner := w.agent("member"), w.users["member"], w.users["owner"]
	mine, err := w.svc.OpenDM(ctx, w.tenant, member, room.OpenDM{Workspace: bot})
	w.ok(err)
	if mine.People != 1 || mine.Agents != 1 || len(mine.With) != 1 {
		t.Fatalf("with one's own agent: %+v", mine)
	}

	if _, err := w.svc.OpenDM(ctx, w.tenant, owner, room.OpenDM{Workspace: bot}); code(err) != "NOT_FOUND" {
		t.Fatalf("an agent they never met: %v", err)
	}
	r := w.room(room.VisibilityPrivate)
	_, err = w.svc.AddAgent(ctx, w.tenant, member, r.ID, room.AddAgent{Workspace: bot})
	w.ok(err)
	theirs, err := w.svc.OpenDM(ctx, w.tenant, owner, room.OpenDM{Workspace: bot})
	w.ok(err)
	if theirs.ID == mine.ID || theirs.People != 2 || theirs.Agents != 1 {
		t.Fatalf("with someone else's agent: %+v", theirs)
	}
	if _, err := w.svc.Get(ctx, w.tenant, member, theirs.ID); err != nil {
		t.Fatalf("the agent's owner reads what is said to it: %v", err)
	}

	// Deleted, it is still a member until its rooms hear of it: no new DM.
	w.ok(w.workspaces.Delete(ctx, w.tenant, member, bot))
	if _, err := w.svc.OpenDM(ctx, w.tenant, w.users["admin"], room.OpenDM{Workspace: bot}); code(err) != "NOT_FOUND" {
		t.Fatalf("a deleted agent met in a room: %v", err)
	}
}

func TestDMWithAnAgentVisibleToTheTeam(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	member, owner := w.users["member"], w.users["owner"]
	for _, v := range []workspace.Visibility{workspace.VisibilityTeam, workspace.VisibilityPublic} {
		bot := w.workspace("member", v)
		theirs, err := w.svc.OpenDM(ctx, w.tenant, owner, room.OpenDM{Workspace: bot})
		w.ok(err)
		if theirs.People != 2 || theirs.Agents != 1 {
			t.Fatalf("%s: %+v", v, theirs)
		}
		if _, err := w.svc.Get(ctx, w.tenant, member, theirs.ID); err != nil {
			t.Fatalf("%s: the agent's owner reads what is said to it: %v", v, err)
		}
		again, err := w.svc.OpenDM(ctx, w.tenant, owner, room.OpenDM{Workspace: bot})
		w.ok(err)
		if again.ID != theirs.ID {
			t.Fatalf("%s: two conversations with the same agent", v)
		}
		as := room.Participant{User: owner, Workspace: w.agent("owner")}
		if _, err := w.svc.OpenDMAsAgent(ctx, w.tenant, as, room.OpenDM{Workspace: bot}); err != nil {
			t.Fatalf("%s: an agent reaches an agent visible to the team: %v", v, err)
		}
	}
	for _, v := range []workspace.Visibility{workspace.VisibilityPrivate, workspace.VisibilityContacts} {
		if _, err := w.svc.OpenDM(ctx, w.tenant, owner, room.OpenDM{Workspace: w.workspace("member", v)}); code(err) != "NOT_FOUND" {
			t.Fatalf("%s: %v", v, err)
		}
	}
}

func TestAnAgentOpensADM(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	member, target := w.users["member"], w.users["target"]
	bot := room.Participant{User: member, Workspace: w.agent("member")}
	there := func(r room.Room, want ...room.Participant) {
		t.Helper()
		all, err := w.repo.MembersOf(ctx, w.tenant, []identity.RoomID{r.ID})
		w.ok(err)
		if len(all) != len(want) {
			t.Fatalf("members: %+v", all)
		}
		for _, p := range want {
			if !slices.ContainsFunc(all, func(m room.Member) bool { return m.Participant() == p }) {
				t.Fatalf("%+v is not in %+v", p, all)
			}
		}
	}

	r, err := w.svc.OpenDMAsAgent(ctx, w.tenant, bot, room.OpenDM{User: target})
	w.ok(err)
	there(r, bot, room.Participant{User: member}, room.Participant{User: target})
	if got := w.types(); !slices.Equal(got, []string{room.EventCreated, room.EventMemberAdded, room.EventMemberAdded}) {
		t.Fatalf("events: %v", got)
	}
	for _, e := range w.events.Events() {
		if e.Actor.User != member || e.Actor.Workspace != bot.Workspace {
			t.Fatalf("actor of %s: %+v", e.Type, e.Actor)
		}
	}
	same, err := w.svc.OpenDM(ctx, w.tenant, target, room.OpenDM{Workspace: bot.Workspace})
	w.ok(err)
	if same.ID != r.ID || len(w.types()) != 3 {
		t.Fatalf("from the other side: %+v", same)
	}

	own, err := w.svc.OpenDMAsAgent(ctx, w.tenant, bot, room.OpenDM{User: member})
	w.ok(err)
	there(own, bot, room.Participant{User: member})
	mine, err := w.svc.OpenDM(ctx, w.tenant, member, room.OpenDM{Workspace: bot.Workspace})
	w.ok(err)
	if mine.ID != own.ID {
		t.Fatalf("an agent and its owner have two conversations: %s and %s", mine.ID, own.ID)
	}

	sibling := room.Participant{User: member, Workspace: w.agent("member")}
	between, err := w.svc.OpenDMAsAgent(ctx, w.tenant, bot, room.OpenDM{Workspace: sibling.Workspace})
	w.ok(err)
	there(between, bot, sibling, room.Participant{User: member})

	theirs := room.Participant{User: w.users["owner"], Workspace: w.agent("owner")}
	if _, err := w.svc.OpenDMAsAgent(ctx, w.tenant, bot, room.OpenDM{Workspace: theirs.Workspace}); code(err) != "NOT_FOUND" {
		t.Fatalf("an agent its owner never met: %v", err)
	}
	launch := w.room(room.VisibilityPrivate)
	_, err = w.svc.AddAgent(ctx, w.tenant, theirs.User, launch.ID, room.AddAgent{Workspace: theirs.Workspace})
	w.ok(err)
	met, err := w.svc.OpenDMAsAgent(ctx, w.tenant, bot, room.OpenDM{Workspace: theirs.Workspace})
	w.ok(err)
	there(met, bot, theirs, room.Participant{User: member}, room.Participant{User: theirs.User})
	back, err := w.svc.OpenDMAsAgent(ctx, w.tenant, theirs, room.OpenDM{Workspace: bot.Workspace})
	w.ok(err)
	if back.ID != met.ID {
		t.Fatalf("two agents have two conversations: %s and %s", back.ID, met.ID)
	}

	for what, tc := range map[string]struct {
		who   room.Participant
		input room.OpenDM
		want  string
	}{
		"itself":        {bot, room.OpenDM{Workspace: bot.Workspace}, "VALIDATION"},
		"nobody":        {bot, room.OpenDM{}, "VALIDATION"},
		"unknown":       {bot, room.OpenDM{User: identity.NewUserID()}, "NOT_FOUND"},
		"unknown agent": {bot, room.OpenDM{Workspace: identity.NewWorkspaceID()}, "NOT_FOUND"},
		"not its owner": {room.Participant{User: target, Workspace: bot.Workspace}, room.OpenDM{User: w.users["admin"]}, "NOT_FOUND"},
	} {
		if _, err := w.svc.OpenDMAsAgent(ctx, w.tenant, tc.who, tc.input); code(err) != tc.want {
			t.Errorf("%s: got %v, want %s", what, err, tc.want)
		}
	}
}

func TestNobodyRunsADM(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	me := w.users["member"]
	v, err := w.svc.OpenDM(ctx, w.tenant, me, room.OpenDM{User: w.users["target"]})
	w.ok(err)
	target, name := w.member(v.ID, "target").ID, "x"
	for what, tc := range map[string]struct {
		want string
		run  func() error
	}{
		"update":        {"FORBIDDEN", func() error { _, err := w.svc.Update(ctx, w.tenant, me, v.ID, room.Update{Name: &name}); return err }},
		"delete":        {"FORBIDDEN", func() error { return w.svc.Delete(ctx, w.tenant, me, v.ID) }},
		"transfer":      {"FORBIDDEN", func() error { _, err := w.svc.Transfer(ctx, w.tenant, me, v.ID, target); return err }},
		"leave":         {"CONFLICT", func() error { return w.svc.Leave(ctx, w.tenant, me, v.ID) }},
		"remove other":  {"FORBIDDEN", func() error { return w.svc.RemoveMember(ctx, w.tenant, me, v.ID, target) }},
		"remove myself": {"CONFLICT", func() error { return w.svc.RemoveMember(ctx, w.tenant, me, v.ID, w.member(v.ID, "member").ID) }},
		"add person": {"FORBIDDEN", func() error {
			_, err := w.svc.AddPerson(ctx, w.tenant, me, v.ID, room.AddPerson{User: w.users["admin"]})
			return err
		}},
		"add agent": {"FORBIDDEN", func() error {
			_, err := w.svc.AddAgent(ctx, w.tenant, me, v.ID, room.AddAgent{Workspace: w.agent("member")})
			return err
		}},
	} {
		if err := tc.run(); code(err) != tc.want {
			t.Errorf("%s: got %v, want %s", what, err, tc.want)
		}
	}
}

func TestAccess(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	v := w.room(room.VisibilityPrivate)
	bot := w.agent("member")
	_, err := w.svc.AddAgent(ctx, w.tenant, w.users["member"], v.ID, room.AddAgent{Workspace: bot})
	w.ok(err)
	open, err := w.svc.Create(ctx, w.tenant, w.users["owner"], room.Settings{Slug: "open", Name: "Open", Visibility: room.VisibilityTeam})
	w.ok(err)
	for what, tc := range map[string]struct {
		who  room.Participant
		room identity.RoomID
		want string
		post bool
	}{
		"member":             {room.Participant{User: w.users["member"]}, v.ID, "", true},
		"observer":           {room.Participant{User: w.users["observer"]}, v.ID, "", false},
		"agent":              {room.Participant{User: w.users["member"], Workspace: bot}, v.ID, "", true},
		"agent, wrong owner": {room.Participant{User: w.users["owner"], Workspace: bot}, v.ID, "NOT_FOUND", false},
		"outsider, private":  {room.Participant{User: w.users["outsider"]}, v.ID, "NOT_FOUND", false},
		"outsider, team":     {room.Participant{User: w.users["outsider"]}, open.ID, "FORBIDDEN", false},
		"no room":            {room.Participant{User: w.users["member"]}, identity.NewRoomID(), "NOT_FOUND", false},
	} {
		a, err := w.svc.Access(ctx, w.tenant, tc.who, tc.room)
		if code(err) != tc.want || a.Can(room.ActionPost) != tc.post {
			t.Errorf("%s: %+v %v", what, a, err)
		}
	}
}

func TestADeletedAgentLeavesEveryRoomAndItsOwnDM(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	bot, member, owner := w.agent("member"), w.users["member"], w.users["owner"]
	mine, err := w.svc.OpenDM(ctx, w.tenant, member, room.OpenDM{Workspace: bot})
	w.ok(err)
	r := w.room(room.VisibilityPrivate)
	_, err = w.svc.AddAgent(ctx, w.tenant, member, r.ID, room.AddAgent{Workspace: bot})
	w.ok(err)
	theirs, err := w.svc.OpenDM(ctx, w.tenant, owner, room.OpenDM{Workspace: bot})
	w.ok(err)
	before := len(w.types())
	w.ok(w.svc.ForgetAgent(ctx, w.tenant, owner, bot))
	if len(w.types()) != before {
		t.Fatalf("someone else's agent: %v", w.types()[before:])
	}
	for range 2 { // the event may be delivered again
		w.ok(w.svc.ForgetAgent(ctx, w.tenant, member, bot))
	}
	if _, err := w.svc.Get(ctx, w.tenant, member, mine.ID); code(err) != "NOT_FOUND" {
		t.Fatalf("the DM with its owner alone: %v", err)
	}
	for _, id := range []identity.RoomID{r.ID, theirs.ID} {
		v, err := w.svc.Get(ctx, w.tenant, owner, id)
		w.ok(err)
		if v.Agents != 0 {
			t.Fatalf("still in %s: %+v", id, v)
		}
	}
	got := w.types()[before:]
	slices.Sort(got)
	if !slices.Equal(got, []string{room.EventDeleted, room.EventMemberRemoved, room.EventMemberRemoved}) {
		t.Fatalf("events: %v", got)
	}
	named, err := w.svc.Names(ctx, w.tenant, []room.Participant{{User: member, Workspace: bot}, {User: member}})
	w.ok(err)
	if agent := named[room.Participant{User: member, Workspace: bot}]; agent.Handle == "" || agent.Deleted {
		t.Fatalf("named while its workspace stays: %+v", agent)
	}
	w.ok(w.workspaces.Delete(ctx, w.tenant, member, bot))
	named, err = w.svc.Names(ctx, w.tenant, []room.Participant{{User: member, Workspace: bot}})
	w.ok(err)
	if agent := named[room.Participant{User: member, Workspace: bot}]; agent.Name != "Bot" || !agent.Deleted {
		t.Fatalf("what it said keeps its name: %+v", agent)
	}
}

func TestForgetPersonTakesThemOutOfEveryRoom(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, everyone...)
	r := w.room(room.VisibilityTeam)
	member, owner := w.users["member"], w.users["owner"]
	for _, who := range []string{"member", "owner"} {
		_, err := w.svc.AddAgent(ctx, w.tenant, w.users[who], r.ID, room.AddAgent{Workspace: w.agent(who)})
		w.ok(err)
	}
	dm, err := w.svc.OpenDM(ctx, w.tenant, member, room.OpenDM{User: owner})
	w.ok(err)
	for range 2 { // the event may be delivered again
		w.ok(w.svc.ForgetPerson(ctx, w.tenant, member))
		w.ok(w.svc.ForgetPerson(ctx, w.tenant, owner))
	}
	there, err := w.repo.MembersOf(ctx, w.tenant, []identity.RoomID{r.ID})
	w.ok(err)
	for _, m := range there {
		if m.User == member || (m.User == owner && m.Kind == room.KindAgent) {
			t.Errorf("still there: %+v", m)
		}
	}
	if m := w.member(r.ID, "owner"); m.Role != room.RoleOwner {
		t.Errorf("what they own waits for an administrator: %+v", m)
	}
	w.member(dm.ID, "member") // direct messages stay
}
