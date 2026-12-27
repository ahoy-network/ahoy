package roomsvc_test

import (
	"slices"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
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
