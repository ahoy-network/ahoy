package room_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// TestRolePowers spells out the whole matrix: a new role or action must be
// added here on purpose.
func TestRolePowers(t *testing.T) {
	want := map[room.Role][]room.Action{
		room.RoleOwner:    {room.ActionPost, room.ActionEditContext, room.ActionAddAgents, room.ActionManage, room.ActionTransfer, room.ActionDelete},
		room.RoleAdmin:    {room.ActionPost, room.ActionEditContext, room.ActionAddAgents, room.ActionManage},
		room.RoleMember:   {room.ActionPost, room.ActionEditContext, room.ActionAddAgents},
		room.RoleObserver: {},
	}
	if len(want) != len(room.Roles()) {
		t.Fatalf("roles without a row: %v", room.Roles())
	}
	channel, dm := room.Room{Kind: room.KindRoom}, room.Room{Kind: room.KindDM}
	for _, r := range room.Roles() {
		if got := channel.Allowed(r); !slices.Equal(got, want[r]) {
			t.Errorf("%s: got %v, want %v", r, got, want[r])
		}
	}
	if got := channel.Allowed(""); len(got) != 0 {
		t.Errorf("someone outside: %v", got)
	}
	if got := dm.Allowed(room.RoleMember); !slices.Equal(got, []room.Action{room.ActionPost}) {
		t.Errorf("a direct message is only for talking: %v", got)
	}
}

func TestDMKeyIsTheSameFromBothSides(t *testing.T) {
	ann, bob, bot := identity.NewUserID(), identity.NewUserID(), identity.NewWorkspaceID()
	person := func(u identity.UserID) room.Participant { return room.Participant{User: u} }
	hers, his := room.Participant{User: ann, Workspace: bot}, room.Participant{User: bob, Workspace: identity.NewWorkspaceID()}
	if (room.OpenDM{User: bob}).Key(person(ann)) != (room.OpenDM{User: ann}).Key(person(bob)) {
		t.Fatal("two people have one conversation")
	}
	if (room.OpenDM{Workspace: bot}).Key(person(ann)) == (room.OpenDM{Workspace: bot}).Key(person(bob)) {
		t.Fatal("each person has their own conversation with an agent")
	}
	if (room.OpenDM{User: bob}).Key(hers) != (room.OpenDM{Workspace: bot}).Key(person(bob)) {
		t.Fatal("a person and an agent have one conversation")
	}
	if (room.OpenDM{Workspace: his.Workspace}).Key(hers) != (room.OpenDM{Workspace: bot}).Key(his) {
		t.Fatal("two agents have one conversation")
	}
	for name, tc := range map[string]struct {
		key  string
		want bool
	}{
		"its owner": {room.OpenDM{Workspace: bot}.Key(person(ann)), true}, "someone else": {room.OpenDM{Workspace: bot}.Key(person(bob)), false},
		"another agent": {room.OpenDM{Workspace: his.Workspace}.Key(hers), false}, "a room": {"", false},
	} {
		if got := (room.Room{DMKey: tc.key}).WithOwner(hers); got != tc.want {
			t.Errorf("with %s: %v", name, got)
		}
	}
	if (room.Room{DMKey: room.OpenDM{User: bob}.Key(person(ann))}).WithOwner(person(ann)) {
		t.Error("a person has no owner")
	}
	for name, tc := range map[string]struct {
		input room.OpenDM
		ok    bool
	}{
		"person": {room.OpenDM{User: bob}, true}, "agent": {room.OpenDM{Workspace: bot}, true},
		"nobody": {room.OpenDM{}, false}, "both": {room.OpenDM{User: bob, Workspace: bot}, false},
	} {
		if err := tc.input.Validate(); (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestLower(t *testing.T) {
	for _, tc := range []struct{ a, b, want room.Role }{
		{room.RoleMember, room.RoleOwner, room.RoleMember},
		{room.RoleMember, room.RoleObserver, room.RoleObserver},
		{room.RoleAdmin, room.RoleAdmin, room.RoleAdmin},
		{room.RoleMember, "", ""},
	} {
		if got := room.Lower(tc.a, tc.b); got != tc.want {
			t.Errorf("Lower(%q, %q) = %q, want %q", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestSettingsValidate(t *testing.T) {
	valid := room.Settings{Slug: "launch-2", Name: "Launch"}
	for name, tc := range map[string]struct {
		change func(*room.Settings)
		ok     bool
	}{
		"defaults":         {func(*room.Settings) {}, true},
		"team and open":    {func(s *room.Settings) { s.Visibility, s.JoinPolicy = room.VisibilityTeam, room.JoinOpen }, true},
		"private and open": {func(s *room.Settings) { s.JoinPolicy = room.JoinOpen }, false},
		"no slug":          {func(s *room.Settings) { s.Slug = "" }, false},
		"slug with spaces": {func(s *room.Settings) { s.Slug = "a b" }, false},
		"slug ends in -":   {func(s *room.Settings) { s.Slug = "a-" }, false},
		"blank name":       {func(s *room.Settings) { s.Name = "  " }, false},
		"long name":        {func(s *room.Settings) { s.Name = strings.Repeat("ñ", room.MaxNameLen+1) }, false},
		"longest name":     {func(s *room.Settings) { s.Name = strings.Repeat("ñ", room.MaxNameLen) }, true},
		"long topic":       {func(s *room.Settings) { s.Topic = strings.Repeat("x", room.MaxTopicLen+1) }, false},
		"bad visibility":   {func(s *room.Settings) { s.Visibility = "public" }, false},
		"bad join policy":  {func(s *room.Settings) { s.JoinPolicy = "maybe" }, false},
		"wake always":      {func(s *room.Settings) { s.WakeMode = room.WakeAlways }, true},
		"bad wake mode":    {func(s *room.Settings) { s.WakeMode = "never" }, false},
	} {
		s := valid
		tc.change(&s)
		if err := s.Validate(); (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestMemberInputs(t *testing.T) {
	user, ws := identity.NewUserID(), identity.NewWorkspaceID()
	for name, tc := range map[string]struct {
		err error
		ok  bool
	}{
		"person":           {room.AddPerson{User: user}.Validate(), true},
		"nobody":           {room.AddPerson{}.Validate(), false},
		"person as owner":  {room.AddPerson{User: user, Role: room.RoleOwner}.Validate(), false},
		"agent":            {room.AddAgent{Workspace: ws, Role: room.RoleObserver}.Validate(), true},
		"no agent":         {room.AddAgent{}.Validate(), false},
		"agent as admin":   {room.AddAgent{Workspace: ws, Role: room.RoleAdmin}.Validate(), false},
		"role to nothing":  {room.ChangeRole{}.Validate(), false},
		"role to admin":    {room.ChangeRole{Role: room.RoleAdmin}.Validate(), true},
		"role to nonsense": {room.ChangeRole{Role: "boss"}.Validate(), false},
	} {
		if (tc.err == nil) != tc.ok {
			t.Errorf("%s: %v", name, tc.err)
		}
	}
}
