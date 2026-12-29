package workspacehttp_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/auth/adapters/authfake"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teamfake"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacehttp"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacemem"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacesvc"
	"github.com/gofiber/fiber/v3"
)

var (
	tenant = identity.NewTenantID()
	alice  = identity.NewUserID()
	bob    = identity.NewUserID()
)

// newApp mounts the handler behind a stub authentication middleware that
// reads the caller from the X-Test-User header, and a fake Authorizer.
func newApp(t *testing.T, authz authfake.Authorizer) *fiber.App {
	t.Helper()
	return newTeamApp(t, authz, teamfake.New(alice, bob))
}

func newTeamApp(t *testing.T, authz authfake.Authorizer, people *teamfake.Directory) *fiber.App {
	t.Helper()
	svc := workspacesvc.New(workspacemem.New(), platformoss.UnlimitedPlans{}, txn.Inline{}, &eventtest.Recorder{}).WithTeam(people)
	h := workspacehttp.New(svc, svc)
	app := fiber.New(fiber.Config{ErrorHandler: httpx.ErrorHandler(slog.New(slog.NewTextHandler(io.Discard, nil)))})
	api := app.Group("/api/v1", func(c fiber.Ctx) error {
		switch c.Get("X-Test-User") {
		case "alice":
			httpx.SetPrincipal(c, identity.Principal{User: alice, Tenant: tenant})
		case "bob":
			httpx.SetPrincipal(c, identity.Principal{User: bob, Tenant: tenant})
		default:
			return fiber.NewError(http.StatusUnauthorized) // never reached in these tests
		}
		return c.Next()
	})
	guard := httpx.Guard(func(p permission.Permission) fiber.Handler {
		return func(c fiber.Ctx) error {
			pr, err := httpx.PrincipalOf(c)
			if err != nil {
				return err
			}
			if err := authz.Authorize(c.Context(), pr, p); err != nil {
				return err
			}
			return c.Next()
		}
	})
	h.Register(api, guard)
	return app
}

func do(t *testing.T, app *fiber.App, method, path, user, body string) (*http.Response, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if user != "" {
		req.Header.Set("X-Test-User", user)
	}
	res, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return res, out
}

func errCode(body map[string]any) string {
	e, _ := body["error"].(map[string]any)
	code, _ := e["code"].(string)
	return code
}

func full() authfake.Authorizer {
	return authfake.Allow(permission.WorkspaceRead, permission.WorkspaceWrite)
}

func TestCreateListGet(t *testing.T) {
	app := newApp(t, full())
	res, body := do(t, app, "POST", "/api/v1/workspaces", "alice", `{"handle":"main","name":"Main","description":"d"}`)
	if res.StatusCode != 201 {
		t.Fatalf("create: %d %v", res.StatusCode, body)
	}
	id, _ := body["id"].(string)
	if id == "" || body["handle"] != "main" || body["visibility"] != "team" || body["owner_id"] != alice.String() {
		t.Fatalf("unexpected body %v", body)
	}

	res, body = do(t, app, "GET", "/api/v1/workspaces", "alice", "")
	items, _ := body["items"].([]any)
	if res.StatusCode != 200 || len(items) != 1 {
		t.Fatalf("list: %d %v", res.StatusCode, body)
	}
	if page, _ := body["page"].(map[string]any); page["total"].(float64) != 1 {
		t.Fatalf("page: %v", body["page"])
	}

	res, body = do(t, app, "GET", "/api/v1/workspaces/"+id, "alice", "")
	if res.StatusCode != 200 || body["id"] != id {
		t.Fatalf("get: %d %v", res.StatusCode, body)
	}
}

func TestEmptyListIsArray(t *testing.T) {
	app := newApp(t, full())
	_, body := do(t, app, "GET", "/api/v1/workspaces", "alice", "")
	if items, ok := body["items"].([]any); !ok || len(items) != 0 {
		t.Fatalf("items must be [], got %v", body["items"])
	}
}

func TestOtherUsersWorkspaceIsNotFound(t *testing.T) {
	app := newApp(t, full())
	_, body := do(t, app, "POST", "/api/v1/workspaces", "alice", `{"handle":"main","name":"Main"}`)
	res, errBody := do(t, app, "GET", "/api/v1/workspaces/"+body["id"].(string), "bob", "")
	if res.StatusCode != 404 || errCode(errBody) != "NOT_FOUND" {
		t.Fatalf("want 404 NOT_FOUND, got %d %v", res.StatusCode, errBody)
	}
	_, list := do(t, app, "GET", "/api/v1/workspaces", "bob", "")
	if items := list["items"].([]any); len(items) != 0 {
		t.Fatalf("bob must not see alice's workspaces: %v", items)
	}
}

func TestMalformedIDIsNotFound(t *testing.T) {
	app := newApp(t, full())
	res, body := do(t, app, "GET", "/api/v1/workspaces/not-a-uuid", "alice", "")
	if res.StatusCode != 404 || errCode(body) != "NOT_FOUND" {
		t.Fatalf("got %d %v", res.StatusCode, body)
	}
}

func TestErrorMapping(t *testing.T) {
	app := newApp(t, full())
	tests := []struct {
		name, body string
		status     int
		code       string
	}{
		{"invalid json", `{`, 400, "VALIDATION"},
		{"invalid handle", `{"handle":"Bad Handle","name":"x"}`, 400, "VALIDATION"},
		{"missing name", `{"handle":"ok"}`, 400, "VALIDATION"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res, body := do(t, app, "POST", "/api/v1/workspaces", "alice", tc.body)
			if res.StatusCode != tc.status || errCode(body) != tc.code {
				t.Fatalf("got %d %v", res.StatusCode, body)
			}
		})
	}
	do(t, app, "POST", "/api/v1/workspaces", "alice", `{"handle":"dup","name":"x"}`)
	res, body := do(t, app, "POST", "/api/v1/workspaces", "alice", `{"handle":"dup","name":"x"}`)
	if res.StatusCode != 409 || errCode(body) != "CONFLICT" {
		t.Fatalf("duplicate: got %d %v", res.StatusCode, body)
	}
}

func TestPermissionsAreEnforcedPerRoute(t *testing.T) {
	readOnly := newApp(t, authfake.Allow(permission.WorkspaceRead))
	res, body := do(t, readOnly, "POST", "/api/v1/workspaces", "alice", `{"handle":"main","name":"Main"}`)
	if res.StatusCode != 403 || errCode(body) != "FORBIDDEN" {
		t.Fatalf("write without permission: %d %v", res.StatusCode, body)
	}
	if res, _ := do(t, readOnly, "GET", "/api/v1/workspaces", "alice", ""); res.StatusCode != 200 {
		t.Fatalf("read with permission: %d", res.StatusCode)
	}

	none := newApp(t, authfake.Allow())
	for _, path := range []string{"/api/v1/workspaces", "/api/v1/workspaces/" + identity.NewWorkspaceID().String()} {
		if res, _ := do(t, none, "GET", path, "alice", ""); res.StatusCode != 403 {
			t.Fatalf("GET %s without permission: %d", path, res.StatusCode)
		}
	}
}

func TestPaginationParams(t *testing.T) {
	app := newApp(t, full())
	for _, h := range []string{"a", "b", "c"} {
		do(t, app, "POST", "/api/v1/workspaces", "alice", `{"handle":"`+h+`","name":"x"}`)
	}
	_, body := do(t, app, "GET", "/api/v1/workspaces?limit=2&offset=1", "alice", "")
	if len(body["items"].([]any)) != 2 || body["page"].(map[string]any)["total"].(float64) != 3 {
		t.Fatalf("pagination: %v", body)
	}
	for _, q := range []string{"limit=0", "limit=abc", "offset=-1"} {
		if res, body := do(t, app, "GET", "/api/v1/workspaces?"+q, "alice", ""); res.StatusCode != 400 || errCode(body) != "VALIDATION" {
			t.Fatalf("?%s: got %d %v", q, res.StatusCode, body)
		}
	}
}

func TestUpdate(t *testing.T) {
	app := newApp(t, full())
	_, body := do(t, app, "POST", "/api/v1/workspaces", "alice", `{"handle":"main","name":"Main","description":"d"}`)
	path := "/api/v1/workspaces/" + body["id"].(string)
	res, body := do(t, app, "PATCH", path, "alice", `{"name":"New","visibility":"public"}`)
	if res.StatusCode != 200 || body["name"] != "New" || body["visibility"] != "public" || body["description"] != "d" {
		t.Fatalf("update: %d %v", res.StatusCode, body)
	}
	if body["wake_policy"] != "anyone" || body["paused"] != false || body["show_session"] != true {
		t.Errorf("defaults: %v", body)
	}
	if res, body := do(t, app, "PATCH", path, "alice", `{"wake_policy":"approval","paused":true}`); res.StatusCode != 200 || body["wake_policy"] != "approval" || body["paused"] != true {
		t.Errorf("wake settings: %d %v", res.StatusCode, body)
	}
	if res, body := do(t, app, "PATCH", path, "alice", `{"show_session":false}`); res.StatusCode != 200 || body["show_session"] != false || body["paused"] != true {
		t.Errorf("show session: %d %v", res.StatusCode, body)
	}
	if res, _ := do(t, app, "PATCH", path, "alice", `{"wake_policy":"never"}`); res.StatusCode != 400 {
		t.Errorf("unknown policy: %d", res.StatusCode)
	}
	if res, _ := do(t, app, "PATCH", path, "bob", `{"name":"Mine"}`); res.StatusCode != 404 {
		t.Fatalf("another owner: %d", res.StatusCode)
	}
	if res, _ := do(t, app, "PATCH", path, "alice", `{}`); res.StatusCode != 400 {
		t.Fatalf("nothing to change: %d", res.StatusCode)
	}
	readOnly := newApp(t, authfake.Allow(permission.WorkspaceRead))
	if res, _ := do(t, readOnly, "PATCH", path, "alice", `{"name":"x"}`); res.StatusCode != 403 {
		t.Fatalf("without permission: %d", res.StatusCode)
	}
}

func TestDelete(t *testing.T) {
	app := newApp(t, full())
	_, body := do(t, app, "POST", "/api/v1/workspaces", "alice", `{"handle":"main","name":"Main"}`)
	path := "/api/v1/workspaces/" + body["id"].(string)
	readOnly := newApp(t, authfake.Allow(permission.WorkspaceRead))
	if res, _ := do(t, readOnly, "DELETE", path, "alice", ""); res.StatusCode != 403 {
		t.Fatalf("without permission: %d", res.StatusCode)
	}
	if res, _ := do(t, app, "DELETE", path, "bob", ""); res.StatusCode != 404 {
		t.Fatalf("another owner: %d", res.StatusCode)
	}
	if res, _ := do(t, app, "DELETE", "/api/v1/workspaces/nope", "alice", ""); res.StatusCode != 404 {
		t.Fatalf("malformed id: %d", res.StatusCode)
	}
	if res, _ := do(t, app, "DELETE", path, "alice", ""); res.StatusCode != 204 {
		t.Fatalf("delete: %d", res.StatusCode)
	}
	if res, _ := do(t, app, "GET", path, "alice", ""); res.StatusCode != 404 {
		t.Fatalf("get after delete: %d", res.StatusCode)
	}
	if res, _ := do(t, app, "DELETE", path, "alice", ""); res.StatusCode != 404 {
		t.Fatalf("again: %d", res.StatusCode)
	}
	if res, _ := do(t, app, "POST", "/api/v1/workspaces", "alice", `{"handle":"main","name":"Main again"}`); res.StatusCode != 201 {
		t.Fatalf("the handle is free again: %d", res.StatusCode)
	}
}
