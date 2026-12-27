package inboxhttp_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/inbox"
	"github.com/ahoy-network/ahoy/server/internal/inbox/adapters/inboxhttp"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/gofiber/fiber/v3"
)

// stub answers with one item and remembers what it was asked.
type stub struct {
	inbox.Commands
	view   inbox.View
	filter inbox.Filter
	page   query.Pagination
	action inbox.Decision

	receipts []inbox.Receipt
	asked    [3]string // user, room and message of the last Receipts
}

func (s *stub) Receipts(_ context.Context, _ identity.TenantID, user identity.UserID, in identity.RoomID, id identity.MessageID) ([]inbox.Receipt, error) {
	s.asked = [3]string{user.String(), in.String(), id.String()}
	if id != s.view.Said.ID {
		return nil, errx.NotFound("message not found")
	}
	return s.receipts, nil
}

func (s *stub) List(_ context.Context, _ identity.TenantID, _ identity.UserID, f inbox.Filter, page query.Pagination) (query.Paginated[inbox.View], error) {
	s.filter, s.page = f, page
	return query.Paginated[inbox.View]{Items: []inbox.View{s.view}, Page: query.Page{Limit: page.Limit, Total: 1}}, nil
}

func (s *stub) Act(_ context.Context, _ identity.TenantID, _ identity.UserID, id identity.InboxItemID, d inbox.Decision) (inbox.View, error) {
	s.action = d
	if id != s.view.ID {
		return inbox.View{}, errx.NotFound("inbox item not found")
	}
	return s.view, nil
}

func newStub() *stub {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	r := room.New(identity.NewTenantID(), room.Settings{Slug: "launch", Name: "Launch"}, at)
	owner, author := identity.NewUserID(), room.Participant{User: identity.NewUserID(), Workspace: identity.NewWorkspaceID()}
	m := message.Message{ID: identity.NewMessageID(), Room: r.ID, Thread: identity.NewMessageID(), Body: "hi", Author: message.Author{Participant: author}, CreatedAt: at}
	return &stub{view: inbox.View{
		Item: inbox.Item{
			ID: identity.NewInboxItemID(), Owner: owner, Workspace: identity.NewWorkspaceID(), Room: r.ID, Message: m.ID,
			Reason: inbox.ReasonMention, State: inbox.StateAwaiting, CreatedAt: at, UpdatedAt: at,
		},
		Agent: room.Named{Handle: "ann/laptop", Name: "Laptop"}, Room: r, Said: m, By: room.Named{Handle: "bob/server", Name: "Server"},
	}}
}

func call(t *testing.T, s *stub, held permission.Permission, method, path, send string) (int, map[string]any) {
	t.Helper()
	app := fiber.New(fiber.Config{Immutable: true, ErrorHandler: httpx.ErrorHandler(slog.New(slog.NewTextHandler(io.Discard, nil)))})
	r := app.Group("/api/v1", func(c fiber.Ctx) error {
		httpx.SetPrincipal(c, identity.Principal{User: s.view.Owner, Tenant: identity.NewTenantID()})
		return c.Next()
	})
	inboxhttp.New(s, s).Register(r, func(p permission.Permission) fiber.Handler {
		return func(c fiber.Ctx) error {
			if p != held {
				return errx.Forbidden("missing permission")
			}
			return c.Next()
		}
	})
	res, err := app.Test(httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(send)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	out := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func TestList(t *testing.T) {
	s := newStub()
	agent := s.view.Workspace
	status, body := call(t, s, permission.WorkspaceRead, "GET", "/inbox?state=awaiting_approval&limit=5&workspace_id="+agent.String(), "")
	if status != 200 || !reflect.DeepEqual(s.filter, inbox.Filter{State: inbox.StateAwaiting, Workspace: agent}) || s.page.Limit != 5 {
		t.Fatalf("%d %+v %+v", status, s.filter, s.page)
	}
	const at = "2026-01-02T03:04:05Z"
	want := map[string]any{
		"id": s.view.ID.String(), "reason": "mention", "state": "awaiting_approval", "hold": "",
		"agent": map[string]any{"workspace_id": agent.String(), "handle": "ann/laptop", "name": "Laptop"},
		"room":  map[string]any{"id": s.view.Room.ID.String(), "kind": "room", "slug": "launch", "name": "Launch"},
		"message": map[string]any{
			"id": s.view.Said.ID.String(), "thread_id": s.view.Said.Thread.String(), "body": "hi", "version": at, "created_at": at,
			"author": map[string]any{
				"kind": "agent", "user_id": s.view.Said.Author.User.String(), "workspace_id": s.view.Said.Author.Workspace.String(),
				"handle": "bob/server", "name": "Server",
			},
		},
		"actions": []any{"approve", "deny"}, "created_at": at, "updated_at": at,
	}
	if got := body["items"].([]any)[0]; !reflect.DeepEqual(got, want) {
		t.Errorf("item:\n got %v\nwant %v", got, want)
	}
	if status, _ = call(t, s, permission.WorkspaceRead, "GET", "/inbox?workspace_id=nope", ""); status != 400 {
		t.Errorf("malformed workspace: %d", status)
	}
	if status, _ = call(t, s, permission.WorkspaceWrite, "GET", "/inbox", ""); status != 403 {
		t.Errorf("without permission: %d", status)
	}
}

func TestAct(t *testing.T) {
	const read = "2026-01-02T03:04:05.000006Z"
	version := time.Date(2026, 1, 2, 3, 4, 5, 6000, time.UTC)
	for _, tc := range []struct {
		send string
		want inbox.Decision
	}{
		{`{"version":"` + read + `"}`, inbox.Decision{Action: inbox.ActionApprove, Version: version}},
		{"", inbox.Decision{Action: inbox.ActionDeny}},
		{"", inbox.Decision{Action: inbox.ActionAck}},
	} {
		s, action := newStub(), string(tc.want.Action)
		path := "/inbox/" + s.view.ID.String() + "/" + action
		status, body := call(t, s, permission.WorkspaceWrite, "POST", path, tc.send)
		if status != 200 || s.action != tc.want || body["id"] != s.view.ID.String() {
			t.Errorf("%s: %d %+v %v", action, status, s.action, body)
		}
		if status, _ := call(t, s, permission.WorkspaceRead, "POST", path, tc.send); status != 403 {
			t.Errorf("%s without permission: %d", action, status)
		}
		for _, id := range []string{"nope", identity.NewInboxItemID().String()} {
			if status, _ := call(t, s, permission.WorkspaceWrite, "POST", "/inbox/"+id+"/"+action, tc.send); status != 404 {
				t.Errorf("%s %s: %d", action, id, status)
			}
		}
	}
	s := newStub()
	if status, _ := call(t, s, permission.WorkspaceWrite, "POST", "/inbox/"+s.view.ID.String()+"/approve", `{"version":"soon"}`); status != 400 {
		t.Errorf("malformed version: %d", status)
	}
}

func TestReceipts(t *testing.T) {
	s := newStub()
	agent := identity.NewWorkspaceID()
	s.receipts = []inbox.Receipt{{Workspace: agent, Agent: room.Named{Handle: "ann/laptop", Name: "Laptop"}, State: inbox.ReceiptHeld}}
	path := "/rooms/" + s.view.Room.ID.String() + "/messages/" + s.view.Said.ID.String() + "/receipts"
	status, body := call(t, s, permission.RoomRead, "GET", path, "")
	want := []any{map[string]any{"agent": map[string]any{"workspace_id": agent.String(), "handle": "ann/laptop", "name": "Laptop"}, "state": "held"}}
	if status != 200 || !reflect.DeepEqual(body["items"], want) {
		t.Errorf("receipts: %d %v", status, body)
	}
	if s.asked != [3]string{s.view.Owner.String(), s.view.Room.ID.String(), s.view.Said.ID.String()} {
		t.Errorf("asked: %v", s.asked)
	}
	if status, _ = call(t, s, permission.RoomWrite, "GET", path, ""); status != 403 {
		t.Errorf("without permission: %d", status)
	}

	s.receipts = nil
	if status, body = call(t, s, permission.RoomRead, "GET", path, ""); status != 200 || !reflect.DeepEqual(body["items"], []any{}) {
		t.Errorf("none: %d %v", status, body)
	}
	for _, bad := range []string{
		"/rooms/nope/messages/" + s.view.Said.ID.String() + "/receipts",
		"/rooms/" + s.view.Room.ID.String() + "/messages/nope/receipts",
		"/rooms/" + s.view.Room.ID.String() + "/messages/" + identity.NewMessageID().String() + "/receipts",
	} {
		if status, _ = call(t, s, permission.RoomRead, "GET", bad, ""); status != 404 {
			t.Errorf("%s: %d", bad, status)
		}
	}
}
