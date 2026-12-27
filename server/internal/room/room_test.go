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
		room.RoleOwner:    {room.ActionAddAgents, room.ActionManage, room.ActionTransfer, room.ActionDelete},
		room.RoleAdmin:    {room.ActionAddAgents, room.ActionManage},
		room.RoleMember:   {room.ActionAddAgents},
		room.RoleObserver: {},
	}
	if len(want) != len(room.Roles()) {
		t.Fatalf("roles without a row: %v", room.Roles())
	}
	for _, r := range room.Roles() {
		if got := r.Allowed(); !slices.Equal(got, want[r]) {
			t.Errorf("%s: got %v, want %v", r, got, want[r])
		}
	}
	if got := room.Role("").Allowed(); len(got) != 0 {
		t.Errorf("someone outside: %v", got)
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
