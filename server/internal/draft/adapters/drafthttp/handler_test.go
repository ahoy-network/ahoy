package drafthttp_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/draft"
	"github.com/ahoy-network/ahoy/server/internal/draft/adapters/drafthttp"
	"github.com/ahoy-network/ahoy/server/internal/draft/adapters/draftmem"
	"github.com/ahoy-network/ahoy/server/internal/draft/draftsvc"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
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
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacemem"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacesvc"
	"github.com/gofiber/fiber/v3"
)

func TestDraftsOverHTTP(t *testing.T) {
	ctx, tenant := t.Context(), identity.NewTenantID()
	users := map[string]identity.UserID{"ann": identity.NewUserID(), "bob": identity.NewUserID()}
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	people := personmem.New()
	for h, id := range users {
		_, err := people.Create(ctx, person.Person{Tenant: tenant, User: id, Handle: h, Profile: person.Profile{Name: strings.ToUpper(h)}})
		ok(err)
	}
	events, plans := &eventtest.Recorder{}, platformoss.UnlimitedPlans{}
	workspaces := workspacesvc.New(workspacemem.New(), plans, txn.Inline{}, events)
	rooms := roomsvc.New(roomsvc.Deps{
		Guests: teamfake.Guests{}, Repository: roommem.New(), People: personsvc.New(people, txn.Inline{}, events), Workspaces: workspaces, Plans: plans, Tx: txn.Inline{}, Events: events,
	})
	messages := messagesvc.New(messagesvc.Deps{Repository: messagemem.New(), Rooms: rooms, Tx: txn.Inline{}, Events: events})
	svc := draftsvc.New(draftsvc.Deps{
		Repository: draftmem.New(), Messages: messages, Posting: messages, Rooms: rooms, Workspaces: workspaces, Tx: txn.Inline{}, Events: events,
	})
	app := fiber.New(fiber.Config{Immutable: true, ErrorHandler: httpx.ErrorHandler(slog.New(slog.NewTextHandler(io.Discard, nil)))})
	r := app.Group("/api/v1", func(c fiber.Ctx) error {
		httpx.SetPrincipal(c, identity.Principal{User: users[c.Get("X-User")], Tenant: tenant})
		return c.Next()
	})
	drafthttp.New(svc, svc).Register(r, func(p permission.Permission) fiber.Handler {
		return func(c fiber.Ctx) error {
			if held := c.Get("X-Permissions"); held != "" && !strings.Contains(held, string(p)) {
				return errx.Forbidden("missing permission")
			}
			return c.Next()
		}
	})
	do := func(status int, user, method, path, body string, permissions ...string) map[string]any {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, method, "/api/v1"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-User", user)
		req.Header.Set("X-Permissions", strings.Join(permissions, " "))
		res, err := app.Test(req)
		ok(err)
		defer func() { _ = res.Body.Close() }()
		raw, _ := io.ReadAll(res.Body)
		if res.StatusCode != status {
			t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, raw)
		}
		out := map[string]any{}
		_ = json.Unmarshal(raw, &out)
		return out
	}

	desk, err := workspaces.Create(ctx, tenant, users["ann"], workspace.Create{Handle: "desk", Name: "Desk"})
	ok(err)
	dm, err := rooms.OpenDM(ctx, tenant, users["bob"], room.OpenDM{User: users["ann"]})
	ok(err)
	m, err := messages.Post(ctx, tenant, room.Participant{User: users["bob"]}, dm.ID, message.Post{Body: "ready?"})
	ok(err)
	path, body := "/rooms/"+dm.ID.String()+"/messages/"+m.ID.String()+"/draft", `{"workspace_id":"`+desk.ID.String()+`"}`

	do(403, "ann", "POST", path, body, "ahoy:room:read")
	do(400, "ann", "POST", path, `{}`)
	do(404, "ann", "POST", "/rooms/nope/messages/nope/draft", body)
	do(404, "bob", "POST", path, body)
	made := do(201, "ann", "POST", path, body)
	if made["state"] != "asked" || made["origin"] != "asked" || made["body"] != "" || made["agent"].(map[string]any)["name"] != "Desk" ||
		made["message"].(map[string]any)["body"] != "ready?" || made["room"].(map[string]any)["between"] != "people" {
		t.Fatalf("asked: %v", made)
	}
	one := "/drafts/" + made["id"].(string)
	do(409, "ann", "POST", one+"/send", `{"body":"yes"}`)
	id, err := identity.ParseDraftID(made["id"].(string))
	ok(err)
	_, err = svc.Prepare(ctx, tenant, room.Participant{User: users["ann"], Workspace: desk.ID}, id, draft.Written{Body: "yes"})
	ok(err)
	if items := do(200, "ann", "GET", "/drafts", "")["items"].([]any); len(items) != 1 || items[0].(map[string]any)["body"] != "yes" {
		t.Fatalf("list: %v", items)
	}
	if items := do(200, "bob", "GET", "/drafts", "")["items"].([]any); len(items) != 0 {
		t.Fatalf("someone else's: %v", items)
	}
	do(404, "bob", "POST", one+"/send", `{"body":"yes"}`)
	do(404, "bob", "DELETE", one, "")
	do(400, "ann", "POST", one+"/send", `{"body":" "}`)
	if sent := do(200, "ann", "POST", one+"/send", `{"body":"yes!"}`); sent["room_id"] != dm.ID.String() || sent["message_id"] == "" {
		t.Fatalf("sent: %v", sent)
	}
	do(409, "ann", "DELETE", one, "")
	do(404, "ann", "DELETE", "/drafts/nope", "")
	again := do(201, "ann", "POST", path, body)
	do(204, "ann", "DELETE", "/drafts/"+again["id"].(string), "")
	do(204, "ann", "DELETE", "/drafts/"+again["id"].(string), "")
}
