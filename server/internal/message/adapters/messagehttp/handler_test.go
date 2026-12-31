package messagehttp_test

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
	"github.com/ahoy-network/ahoy/server/internal/message/adapters/messagehttp"
	"github.com/ahoy-network/ahoy/server/internal/message/adapters/messagemem"
	"github.com/ahoy-network/ahoy/server/internal/message/messagesvc"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/person/adapters/personmem"
	"github.com/ahoy-network/ahoy/server/internal/person/personsvc"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/room/adapters/roommem"
	"github.com/ahoy-network/ahoy/server/internal/room/roomsvc"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teamfake"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacemem"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacesvc"
	"github.com/gofiber/fiber/v3"
)

type api struct {
	t     *testing.T
	app   *fiber.App
	users map[string]identity.UserID
	base  string // of the messages in the direct message between ann and bob
	open  string // and of those in a channel of the two
}

func newAPI(t *testing.T) *api {
	t.Helper()
	tenant := identity.NewTenantID()
	a := &api{t: t, users: map[string]identity.UserID{"ann": identity.NewUserID(), "bob": identity.NewUserID(), "eve": identity.NewUserID()}}
	people := personmem.New()
	for h, id := range a.users {
		if _, err := people.Create(t.Context(), person.Person{Tenant: tenant, User: id, Handle: h, Profile: person.Profile{Name: strings.ToUpper(h)}}); err != nil {
			t.Fatal(err)
		}
	}
	events, plans := &eventtest.Recorder{}, platformoss.UnlimitedPlans{}
	rooms := roomsvc.New(roomsvc.Deps{
		Guests: teamfake.Guests{}, Repository: roommem.New(), People: personsvc.New(people, txn.Inline{}, events),
		Workspaces: workspacesvc.New(workspacemem.New(), plans, txn.Inline{}, events), Plans: plans, Tx: txn.Inline{}, Events: events,
	})
	dm, err := rooms.OpenDM(t.Context(), tenant, a.users["ann"], room.OpenDM{User: a.users["bob"]})
	if err != nil {
		t.Fatal(err)
	}
	a.base = "/rooms/" + dm.ID.String()
	launch, err := rooms.Create(t.Context(), tenant, a.users["ann"], room.Settings{Slug: "launch", Name: "Launch"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rooms.AddPerson(t.Context(), tenant, a.users["ann"], launch.ID, room.AddPerson{User: a.users["bob"], Role: room.RoleMember}); err != nil {
		t.Fatal(err)
	}
	a.open = "/rooms/" + launch.ID.String()
	svc := messagesvc.New(messagesvc.Deps{Repository: messagemem.New(), Rooms: rooms, Tx: txn.Inline{}, Events: events})
	a.app = fiber.New(fiber.Config{Immutable: true, ErrorHandler: httpx.ErrorHandler(slog.New(slog.NewTextHandler(io.Discard, nil)))})
	r := a.app.Group("/api/v1", func(c fiber.Ctx) error {
		httpx.SetPrincipal(c, identity.Principal{User: a.users[c.Get("X-User")], Tenant: tenant})
		return c.Next()
	})
	messagehttp.New(svc, svc).Register(r, func(p permission.Permission) fiber.Handler {
		return func(c fiber.Ctx) error {
			if held := c.Get("X-Permissions"); held != "" && !strings.Contains(held, string(p)) {
				return errx.Forbidden("missing permission")
			}
			return c.Next()
		}
	})
	return a
}

func (a *api) must(status int, user, method, path, body string, permissions ...string) map[string]any {
	a.t.Helper()
	req := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-User", user)
	req.Header.Set("X-Permissions", strings.Join(permissions, " "))
	res, err := a.app.Test(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != status {
		a.t.Fatalf("%s %s %s as %s: got %d %s, want %d", method, path, body, user, res.StatusCode, raw, status)
	}
	if status == 201 && !strings.HasPrefix(res.Header.Get("Location"), "/api/v1"+strings.TrimSuffix(path, "/messages")+"/messages/") {
		a.t.Errorf("Location: %q", res.Header.Get("Location"))
	}
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return out
}

func texts(list map[string]any) []string {
	out := []string{}
	for _, m := range list["items"].([]any) {
		out = append(out, m.(map[string]any)["body"].(string))
	}
	return out
}

func TestConversation(t *testing.T) {
	a := newAPI(t)
	messages := a.base + "/messages"
	m := a.must(201, "ann", "POST", messages, `{"body":"hi @bob","client_key":"k1"}`)
	author := map[string]any{"kind": "person", "user_id": a.users["ann"].String(), "handle": "ann", "name": "ANN"}
	mentions := []any{map[string]any{"user_id": a.users["bob"].String(), "handle": "bob"}}
	if !reflect.DeepEqual(m["author"], author) || !reflect.DeepEqual(m["mentions"], mentions) ||
		!reflect.DeepEqual(m["actions"], []any{"edit", "delete"}) || m["seq"] != 1.0 || m["client_key"] != "k1" {
		t.Fatalf("posted: %v", m)
	}
	one := fmt.Sprint(messages, "/", m["id"])
	if again := a.must(201, "ann", "POST", messages, `{"body":"hi @bob","client_key":"k1"}`); again["id"] != m["id"] {
		t.Fatalf("a retry: %v", again)
	}
	reply := a.must(201, "bob", "POST", messages, fmt.Sprintf(`{"body":"hey","thread_id":%q}`, m["id"]))
	if reply["thread_id"] != m["id"] {
		t.Fatalf("reply: %v", reply)
	}
	if got := a.must(200, "bob", "GET", one, ""); got["replies"] != 1.0 || got["last_reply_at"] == nil || len(got["actions"].([]any)) != 0 {
		t.Fatalf("as bob: %v", got)
	}
	a.must(201, "bob", "POST", messages, `{"body":"two"}`)

	list := a.must(200, "bob", "GET", messages+"?limit=1", "")
	page := list["page"].(map[string]any)
	if !reflect.DeepEqual(texts(list), []string{"two"}) || page["more"] != true || page["seq"] != 3.0 {
		t.Fatalf("list: %v", list)
	}
	if got := texts(a.must(200, "bob", "GET", messages+"?before=3", "")); !reflect.DeepEqual(got, []string{"hi @bob"}) {
		t.Fatalf("before: %v", got)
	}
	if got := texts(a.must(200, "bob", "GET", fmt.Sprint(messages, "?thread=", m["id"]), "")); !reflect.DeepEqual(got, []string{"hey"}) {
		t.Fatalf("thread: %v", got)
	}
	if got := texts(a.must(200, "bob", "GET", messages+"?files=true", "")); len(got) != 0 {
		t.Fatalf("none has files: %v", got)
	}

	if got := a.must(200, "ann", "PATCH", one, `{"body":"bye"}`); got["body"] != "bye" || got["edited_at"] == nil {
		t.Fatalf("edited: %v", got)
	}
	a.must(403, "bob", "PATCH", one, `{"body":"not mine"}`)
	a.must(403, "bob", "DELETE", one, "")
	a.must(204, "ann", "DELETE", one, "")
	changes := a.must(200, "bob", "GET", fmt.Sprintf("%s/changes?after=%v", messages, page["rev"]), "")
	if got := changes["items"].([]any); len(got) != 1 || got[0].(map[string]any)["deleted_at"] == nil || got[0].(map[string]any)["body"] != "" {
		t.Fatalf("changes: %v", changes)
	}
}

func TestReadAndUnread(t *testing.T) {
	a := newAPI(t)
	a.must(201, "ann", "POST", a.base+"/messages", `{"body":"hi @bob"}`)
	want := []any{map[string]any{"room_id": strings.TrimPrefix(a.base, "/rooms/"), "messages": 1.0, "mentions": 0.0, "threads": 0.0}}
	if got := a.must(200, "bob", "GET", "/unread", "")["items"]; !reflect.DeepEqual(got, want) {
		t.Fatalf("unread: %v", got)
	}
	a.must(204, "bob", "PUT", a.base+"/read", `{"seq":1}`)
	if got := a.must(200, "bob", "GET", "/unread", "")["items"].([]any); len(got) != 0 {
		t.Fatalf("after reading: %v", got)
	}
}

func TestLatest(t *testing.T) {
	a := newAPI(t)
	a.must(201, "ann", "POST", a.base+"/messages", `{"body":"hi"}`)
	a.must(201, "bob", "POST", a.base+"/messages", fmt.Sprintf(`{"body":%q}`, strings.Repeat("ñ", 300)))
	a.must(201, "ann", "POST", a.open+"/messages", `{"body":"in the channel"}`)
	for _, who := range []string{"ann", "bob"} {
		got := a.must(200, who, "GET", "/dms/latest", "")["items"].([]any)
		if len(got) != 1 {
			t.Fatalf("%s: %v", who, got)
		}
		one := got[0].(map[string]any)
		author, last := one["author"].(map[string]any), one["last"].(map[string]any)
		if one["room_id"] != strings.TrimPrefix(a.base, "/rooms/") || author["handle"] != "bob" || last["text"] != strings.Repeat("ñ", 200) {
			t.Fatalf("%s: %v", who, one)
		}
	}
	if got := a.must(200, "eve", "GET", "/dms/latest", "")["items"].([]any); len(got) != 0 {
		t.Fatalf("someone who is in none: %v", got)
	}
	a.must(403, "ann", "GET", "/dms/latest", "", "ahoy:team:read")
}

func TestThreadsOfSomeone(t *testing.T) {
	a := newAPI(t)
	root := a.must(201, "bob", "POST", a.base+"/messages", `{"body":"who comes?"}`)["id"]
	long := strings.Repeat("ñ", 300)
	a.must(201, "ann", "POST", a.base+"/messages", fmt.Sprintf(`{"body":%q,"thread_id":%q}`, long, root))
	threads := func() map[string]any {
		t.Helper()
		found := a.must(200, "bob", "GET", "/activity?kind=thread", "")
		if items := found["items"].([]any); len(items) == 1 && found["page"].(map[string]any)["more"] == false {
			return items[0].(map[string]any)["message"].(map[string]any)["thread"].(map[string]any)
		}
		t.Fatalf("threads: %v", found)
		return nil
	}
	got := threads()
	last, authors := got["last"].(map[string]any), got["authors"].([]any)
	if got["unread"] != 1.0 || last["seq"] != 2.0 || last["text"] != strings.Repeat("ñ", 200) || len(authors) != 1 || authors[0].(map[string]any)["handle"] != "ann" {
		t.Fatalf("thread: %v", got)
	}
	a.must(204, "bob", "PUT", a.base+"/read", fmt.Sprintf(`{"seq":2,"thread_id":%q}`, root))
	if got := threads(); got["unread"] != 0.0 {
		t.Fatalf("after reading it: %v", got)
	}
	a.must(201, "ann", "POST", a.base+"/messages", fmt.Sprintf(`{"body":"me","thread_id":%q}`, root))
	a.must(204, "bob", "PUT", "/activity/read", "")
	if got := threads(); got["unread"] != 0.0 {
		t.Fatalf("after reading all: %v", got)
	}
	a.must(400, "bob", "PUT", a.base+"/read", `{"seq":2,"thread_id":"nope"}`)
	a.must(404, "eve", "PUT", a.base+"/read", fmt.Sprintf(`{"seq":2,"thread_id":%q}`, root))
}

func TestActivity(t *testing.T) {
	a := newAPI(t)
	a.must(201, "ann", "POST", a.base+"/messages", `{"body":"in private @bob"}`)
	a.must(201, "ann", "POST", a.open+"/messages", `{"body":"hi @bob"}`)
	item := func() map[string]any {
		t.Helper()
		items := a.must(200, "bob", "GET", "/activity", "")["items"].([]any)
		if len(items) != 1 {
			t.Fatalf("activity: %v", items)
		}
		return items[0].(map[string]any)
	}
	if got := item(); got["kind"] != "mention" || got["unread"] != true || got["message"].(map[string]any)["body"] != "hi @bob" {
		t.Fatalf("mention: %v", got)
	}
	a.must(204, "bob", "PUT", "/activity/read", "")
	if got := item(); got["unread"] != false {
		t.Fatalf("after reading it: %v", got)
	}
	if got := a.must(200, "ann", "GET", "/activity", "")["items"].([]any); len(got) != 0 {
		t.Fatalf("of who wrote it: %v", got)
	}
	a.must(400, "bob", "GET", "/activity?kind=all", "")
}

func TestRefusals(t *testing.T) {
	a := newAPI(t)
	messages := a.base + "/messages"
	id := a.must(201, "ann", "POST", messages, `{"body":"hi"}`)["id"]
	for _, field := range []string{"author", "user_id", "workspace_id", "tool"} {
		m := a.must(201, "ann", "POST", messages, fmt.Sprintf(`{"body":"hi",%q:"x"}`, field))
		if author := m["author"].(map[string]any); author["kind"] != "person" || author["tool"] != nil || author["handle"] != "ann" {
			t.Errorf("%s in the body changed the author: %v", field, author)
		}
	}
	for _, path := range []string{messages, messages + "/changes", fmt.Sprint(messages, "/", id)} {
		a.must(404, "eve", "GET", path, "")
	}
	a.must(404, "eve", "POST", messages, `{"body":"hi"}`)
	a.must(404, "ann", "GET", "/rooms/nope/messages", "")
	a.must(404, "ann", "GET", messages+"/nope", "")
	a.must(400, "ann", "POST", messages, `{"body":" "}`)
	a.must(400, "ann", "POST", messages, `{`)
	a.must(400, "ann", "GET", messages+"?before=x", "")
	a.must(400, "ann", "GET", messages+"?thread=x", "")
	a.must(400, "ann", "GET", messages+"?files=x", "")
	a.must(400, "ann", "GET", messages+"/changes?after=-1", "")

	const read = "ahoy:room:read"
	a.must(200, "ann", "GET", messages, "", read)
	a.must(204, "ann", "PUT", a.base+"/read", `{"seq":1}`, read)
	a.must(403, "ann", "POST", messages, `{"body":"hi"}`, read)
	a.must(403, "ann", "PATCH", fmt.Sprint(messages, "/", id), `{"body":"x"}`, read)
	a.must(403, "ann", "DELETE", fmt.Sprint(messages, "/", id), "", read)
	a.must(403, "ann", "GET", messages, "", "ahoy:message:send")
}

func TestExchangesNeedSomeoneToLookAt(t *testing.T) {
	a := newAPI(t)
	got := a.must(200, "ann", "GET", "/exchanges?user_id="+a.users["bob"].String(), "")
	if items, ok := got["items"].([]any); !ok || len(items) != 0 || got["page"].(map[string]any)["more"] != false {
		t.Fatalf("a conversation of people is not one: %v", got)
	}
	a.must(400, "ann", "GET", "/exchanges", "")
	a.must(400, "ann", "GET", "/exchanges?user_id=nope", "")
	a.must(400, "ann", "GET", "/exchanges?workspace_id=nope", "")
	a.must(403, "ann", "GET", "/exchanges?user_id="+a.users["bob"].String(), "", "ahoy:message:send")
}
