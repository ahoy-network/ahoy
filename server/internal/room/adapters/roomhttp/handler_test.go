package roomhttp_test

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/person/adapters/personmem"
	"github.com/ahoy-network/ahoy/server/internal/person/personsvc"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/room/adapters/roomhttp"
	"github.com/ahoy-network/ahoy/server/internal/room/adapters/roommem"
	"github.com/ahoy-network/ahoy/server/internal/room/roomsvc"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teamfake"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacemem"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacesvc"
	"github.com/gofiber/fiber/v3"
)

type api struct {
	t     *testing.T
	app   *fiber.App
	users map[string]identity.UserID
	bot   identity.WorkspaceID // ann's
	team  *teamfake.Directory
}

// newAPI serves rooms to ann and bob. The request says who calls, and which
// permissions they hold in X-Permissions (all of them by default).
func newAPI(t *testing.T) *api {
	t.Helper()
	tenant := identity.NewTenantID()
	a := &api{t: t, users: map[string]identity.UserID{"ann": identity.NewUserID(), "bob": identity.NewUserID()}}
	people := personmem.New()
	for h, id := range a.users {
		if _, err := people.Create(t.Context(), person.Person{Tenant: tenant, User: id, Handle: h, Profile: person.Profile{Name: strings.ToUpper(h)}}); err != nil {
			t.Fatal(err)
		}
	}
	events := &eventtest.Recorder{}
	workspaces := workspacesvc.New(workspacemem.New(), platformoss.UnlimitedPlans{}, txn.Inline{}, events)
	bot, err := workspaces.Create(t.Context(), tenant, a.users["ann"], workspace.Create{Handle: "laptop", Name: "Laptop"})
	if err != nil {
		t.Fatal(err)
	}
	a.bot = bot.ID
	directory := teamfake.New(a.users["ann"], a.users["bob"])
	a.team = directory
	svc := roomsvc.New(roomsvc.Deps{
		Repository: roommem.New(), People: personsvc.New(people, txn.Inline{}, events), Workspaces: workspaces,
		Team: directory, Guests: directory, Invitations: directory, Plans: platformoss.UnlimitedPlans{}, Tx: txn.Inline{}, Events: events,
	})
	a.app = fiber.New(fiber.Config{Immutable: true, ErrorHandler: httpx.ErrorHandler(slog.New(slog.NewTextHandler(io.Discard, nil)))})
	r := a.app.Group("/api/v1", func(c fiber.Ctx) error {
		httpx.SetPrincipal(c, identity.Principal{User: a.users[c.Get("X-User")], Tenant: tenant})
		return c.Next()
	})
	roomhttp.New(svc, svc).Register(r, func(p permission.Permission) fiber.Handler {
		return func(c fiber.Ctx) error {
			if held := c.Get("X-Permissions"); held != "" && !strings.Contains(held, string(p)) {
				return errx.Forbidden("missing permission")
			}
			return c.Next()
		}
	})
	return a
}

func (a *api) call(user, method, path, body string, headers ...string) (int, map[string]any) {
	a.t.Helper()
	req := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-User", user)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := a.app.Test(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(res.Body)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	if res.StatusCode == 201 && res.Header.Get("Location") == "" {
		a.t.Errorf("%s %s: 201 without Location", method, path)
	}
	return res.StatusCode, out
}

func (a *api) must(status int, user, method, path, body string) map[string]any {
	a.t.Helper()
	got, out := a.call(user, method, path, body)
	if got != status {
		a.t.Fatalf("%s %s %s as %s: got %d %v, want %d", method, path, body, user, got, out, status)
	}
	return out
}

func TestDirectMessages(t *testing.T) {
	a := newAPI(t)
	dm := a.must(201, "ann", "POST", "/dms", fmt.Sprintf(`{"user_id":%q}`, a.users["bob"]))
	if dm["kind"] != "dm" || !reflect.DeepEqual(dm["actions"], []any{"post"}) {
		t.Fatalf("opened: %v", dm)
	}
	list := a.must(200, "bob", "GET", "/dms", "")["items"].([]any)
	if len(list) != 1 {
		t.Fatalf("bob's: %v", list)
	}
	with := list[0].(map[string]any)["with"].([]any)
	if len(with) != 1 || with[0].(map[string]any)["handle"] != "ann" {
		t.Fatalf("with: %v", with)
	}
	if rooms := a.must(200, "bob", "GET", "/rooms", "")["items"].([]any); len(rooms) != 0 {
		t.Fatalf("a direct message is not a room to browse: %v", rooms)
	}
	a.must(201, "ann", "POST", "/dms", fmt.Sprintf(`{"workspace_id":%q}`, a.bot))
	a.must(400, "ann", "POST", "/dms", `{}`)
	if got, _ := a.call("ann", "POST", "/dms", `{}`, "X-Permissions", "ahoy:room:read"); got != 403 {
		t.Fatalf("read only: %d", got)
	}
}

func TestRoomLifecycle(t *testing.T) {
	a := newAPI(t)
	r := a.must(201, "ann", "POST", "/rooms", `{"slug":"launch","name":"Launch","visibility":"team","join_policy":"open"}`)
	path := "/rooms/" + r["id"].(string)
	if r["role"] != "owner" || !reflect.DeepEqual(r["actions"], []any{"post", "edit_context", "add_agents", "manage", "transfer", "delete"}) || r["people"] != 1.0 {
		t.Fatalf("created: %v", r)
	}

	seen := a.must(200, "bob", "GET", path, "")
	if seen["role"] != "" || !reflect.DeepEqual(seen["actions"], []any{}) {
		t.Fatalf("from outside: %v", seen)
	}
	for q, want := range map[string]int{"": 1, "?joined=true": 0, "?joined=false": 1} {
		if items := a.must(200, "bob", "GET", "/rooms"+q, "")["items"].([]any); len(items) != want {
			t.Errorf("list%s: %d rooms, want %d", q, len(items), want)
		}
	}
	a.must(400, "bob", "GET", "/rooms?joined=maybe", "")

	if joined := a.must(200, "bob", "POST", path+"/join", ""); joined["role"] != "member" {
		t.Fatalf("joined: %v", joined)
	}
	a.must(403, "bob", "PATCH", path, `{"name":"Mine"}`)
	if got := a.must(200, "ann", "PATCH", path, `{"topic":"Ship it"}`); got["topic"] != "Ship it" || got["name"] != "Launch" {
		t.Fatalf("updated: %v", got)
	}
	if r["wake_mode"] != "mention" || r["agents_paused"] != false {
		t.Errorf("wake defaults: %v", r)
	}
	if got := a.must(200, "ann", "PATCH", path, `{"wake_mode":"always","agents_paused":true}`); got["wake_mode"] != "always" || got["agents_paused"] != true {
		t.Errorf("wake settings: %v", got)
	}
	a.must(400, "ann", "PATCH", path, `{"wake_mode":"never"}`)
	if r["context_requires_approval"] != false {
		t.Errorf("context default: %v", r)
	}
	if got := a.must(200, "ann", "PATCH", path, `{"context_requires_approval":true}`); got["context_requires_approval"] != true || got["wake_mode"] != "always" {
		t.Errorf("context setting: %v", got)
	}

	bot := a.must(201, "ann", "POST", path+"/members", fmt.Sprintf(`{"workspace_id":%q,"role":"observer"}`, a.bot))
	if bot["kind"] != "agent" || bot["handle"] != "ann/laptop" || bot["workspace_id"] != a.bot.String() || bot["effective_role"] != "observer" {
		t.Fatalf("agent: %v", bot)
	}
	members := a.must(200, "bob", "GET", path+"/members", "")["items"].([]any)
	if len(members) != 3 {
		t.Fatalf("members: %v", members)
	}
	bob := members[1].(map[string]any)
	if _, has := bob["workspace_id"]; has || bob["handle"] != "bob" || bob["name"] != "BOB" {
		t.Fatalf("person: %v", bob)
	}
	bobPath := path + "/members/" + bob["id"].(string)
	if got := a.must(200, "ann", "PATCH", bobPath, `{"role":"admin"}`); got["role"] != "admin" {
		t.Fatalf("promoted: %v", got)
	}
	if got := a.must(200, "ann", "POST", path+"/transfer", fmt.Sprintf(`{"member_id":%q}`, bob["id"])); got["role"] != "admin" {
		t.Fatalf("transferred: %v", got)
	}
	a.must(204, "ann", "POST", path+"/leave", "")
	a.must(201, "bob", "POST", path+"/members", fmt.Sprintf(`{"user_id":%q}`, a.users["ann"]))
	a.must(204, "bob", "DELETE", path, "")
	a.must(404, "bob", "GET", path, "")
}

func TestPrivateRoomsDoNotExistForOthers(t *testing.T) {
	a := newAPI(t)
	r := a.must(201, "ann", "POST", "/rooms", `{"slug":"secret","name":"Secret"}`)
	path := "/rooms/" + r["id"].(string)
	member := path + "/members/" + identity.NewMemberID().String()
	for _, c := range [][3]string{
		{"GET", path, ""}, {"PATCH", path, `{"name":"x"}`}, {"DELETE", path, ""},
		{"POST", path + "/join", ""}, {"POST", path + "/leave", ""},
		{"POST", path + "/transfer", fmt.Sprintf(`{"member_id":%q}`, identity.NewMemberID())},
		{"GET", path + "/members", ""}, {"POST", path + "/members", fmt.Sprintf(`{"user_id":%q}`, a.users["bob"])},
		{"PATCH", member, `{"role":"admin"}`}, {"DELETE", member, ""},
	} {
		a.must(404, "bob", c[0], c[1], c[2])
	}
	if items := a.must(200, "bob", "GET", "/rooms", "")["items"].([]any); len(items) != 0 {
		t.Fatalf("listed: %v", items)
	}
}

func TestBadRequests(t *testing.T) {
	a := newAPI(t)
	r := a.must(201, "ann", "POST", "/rooms", `{"slug":"launch","name":"Launch"}`)
	path := "/rooms/" + r["id"].(string)
	a.must(409, "ann", "POST", "/rooms", `{"slug":"launch","name":"Again"}`)
	a.must(400, "ann", "POST", "/rooms", `{`)
	a.must(400, "ann", "POST", "/rooms", `{"slug":"Bad Slug","name":"x"}`)
	a.must(400, "ann", "PATCH", path, `{}`)
	a.must(400, "ann", "POST", path+"/members", `{}`)
	a.must(400, "ann", "POST", path+"/members", fmt.Sprintf(`{"user_id":%q,"workspace_id":%q}`, a.users["bob"], a.bot))
	a.must(400, "ann", "POST", path+"/members", `{"user_id":"nope"}`)
	a.must(404, "ann", "GET", "/rooms/nope", "")
	a.must(404, "ann", "DELETE", path+"/members/nope", "")
}

// TestTeamPermissions: a role in the room does not replace the permission of
// the token.
func TestTeamPermissions(t *testing.T) {
	a := newAPI(t)
	r := a.must(201, "ann", "POST", "/rooms", `{"slug":"launch","name":"Launch"}`)
	path := "/rooms/" + r["id"].(string)
	member := path + "/members/" + identity.NewMemberID().String()
	for _, c := range []struct {
		method, path string
		needs        permission.Permission
	}{
		{"GET", "/rooms", permission.RoomRead}, {"GET", path, permission.RoomRead}, {"GET", path + "/members", permission.RoomRead},
		{"POST", path + "/join", permission.RoomRead}, {"POST", path + "/leave", permission.RoomRead},
		{"POST", "/rooms", permission.RoomWrite}, {"PATCH", path, permission.RoomWrite}, {"DELETE", path, permission.RoomWrite},
		{"POST", path + "/transfer", permission.RoomWrite}, {"POST", path + "/members", permission.RoomWrite},
		{"PATCH", member, permission.RoomWrite}, {"DELETE", member, permission.RoomWrite},
	} {
		other := permission.RoomRead
		if c.needs == permission.RoomRead {
			other = permission.RoomWrite
		}
		if got, body := a.call("ann", c.method, c.path, `{}`, "X-Permissions", string(other)); got != 403 {
			t.Errorf("%s %s without %s: %d %v", c.method, c.path, c.needs, got, body)
		}
	}
}
