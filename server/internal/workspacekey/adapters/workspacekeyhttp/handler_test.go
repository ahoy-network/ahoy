package workspacekeyhttp_test

import (
	"context"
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
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacemem"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacesvc"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey/adapters/workspacekeyhttp"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey/adapters/workspacekeymem"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey/workspacekeysvc"
	"github.com/gofiber/fiber/v3"
)

var (
	tenant = identity.NewTenantID()
	alice  = identity.NewUserID()
	bob    = identity.NewUserID()
)

func newApp(t *testing.T, authz authfake.Authorizer) (*fiber.App, workspace.Workspace) {
	t.Helper()
	workspaces := workspacesvc.New(workspacemem.New(), platformoss.UnlimitedPlans{}, txn.Inline{}, &eventtest.Recorder{})
	ws, err := workspaces.Create(context.Background(), tenant, alice, workspace.Create{Handle: "laptop", Name: "Laptop"})
	if err != nil {
		t.Fatal(err)
	}
	svc := workspacekeysvc.New(workspacekeysvc.Deps{Repository: workspacekeymem.New(), Workspaces: workspaces, Tx: txn.Inline{}, Events: &eventtest.Recorder{}})
	app := fiber.New(fiber.Config{ErrorHandler: httpx.ErrorHandler(slog.New(slog.NewTextHandler(io.Discard, nil)))})
	api := app.Group("/api/v1", func(c fiber.Ctx) error {
		switch c.Get("X-Test-User") {
		case "alice":
			httpx.SetPrincipal(c, identity.Principal{User: alice, Tenant: tenant})
		case "bob":
			httpx.SetPrincipal(c, identity.Principal{User: bob, Tenant: tenant})
		default:
			return fiber.NewError(http.StatusUnauthorized)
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
	workspacekeyhttp.New(svc, svc).Register(api, guard)
	return app, ws
}

func do(t *testing.T, app *fiber.App, method, path, user, body string) (*http.Response, string) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-User", user)
	res, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	return res, string(raw)
}

func TestSecretIsInTheAnswerToCreateOnly(t *testing.T) {
	app, ws := newApp(t, authfake.Allow(permission.WorkspaceRead, permission.WorkspaceWrite))
	base := "/api/v1/workspaces/" + ws.ID.String() + "/keys"

	res, body := do(t, app, "POST", base, "alice", `{"name":"laptop"}`)
	if res.StatusCode != http.StatusCreated || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("create: %d %v %s", res.StatusCode, res.Header, body)
	}
	var created struct {
		ID     string `json:"id"`
		Secret string `json:"secret"`
		Hint   string `json:"hint"`
	}
	if err := json.Unmarshal([]byte(body), &created); err != nil || !strings.HasPrefix(created.Secret, "ahk_") || !strings.HasSuffix(created.Secret, created.Hint) {
		t.Fatalf("create body: %s", body)
	}

	_, listed := do(t, app, "GET", base, "alice", "")
	if strings.Contains(listed, created.Secret) || strings.Contains(listed, "secret") || !strings.Contains(listed, created.ID) {
		t.Fatalf("the list must not show the secret: %s", listed)
	}

	res, body = do(t, app, "DELETE", base+"/"+created.ID, "alice", "")
	if res.StatusCode != http.StatusOK || !strings.Contains(body, `"revoked_at":"`) {
		t.Fatalf("revoke: %d %s", res.StatusCode, body)
	}
	if _, listed = do(t, app, "GET", base, "alice", ""); strings.Contains(listed, created.ID) {
		t.Fatalf("a revoked key is still listed: %s", listed)
	}
}

func TestOnlyTheOwnerSeesTheWorkspaceKeys(t *testing.T) {
	app, ws := newApp(t, authfake.Allow(permission.WorkspaceRead, permission.WorkspaceWrite))
	base := "/api/v1/workspaces/" + ws.ID.String() + "/keys"
	for _, c := range []struct{ method, path, body string }{
		{"GET", base, ""}, {"POST", base, `{"name":"x"}`}, {"DELETE", base + "/" + identity.NewWorkspaceKeyID().String(), ""},
		{"GET", "/api/v1/workspaces/nope/keys", ""},
	} {
		if res, body := do(t, app, c.method, c.path, "bob", c.body); res.StatusCode != http.StatusNotFound {
			t.Errorf("%s %s: want 404, got %d %s", c.method, c.path, res.StatusCode, body)
		}
	}
}

func TestGuardsFollowThePermissions(t *testing.T) {
	app, ws := newApp(t, authfake.Allow(permission.WorkspaceRead))
	base := "/api/v1/workspaces/" + ws.ID.String() + "/keys"
	if res, _ := do(t, app, "GET", base, "alice", ""); res.StatusCode != http.StatusOK {
		t.Fatalf("read: %d", res.StatusCode)
	}
	if res, _ := do(t, app, "POST", base, "alice", `{"name":"x"}`); res.StatusCode != http.StatusForbidden {
		t.Fatalf("create without workspace:write: %d", res.StatusCode)
	}
	if res, _ := do(t, app, "POST", base, "alice", `not json`); res.StatusCode != http.StatusForbidden {
		t.Fatalf("guard comes before the body: %d", res.StatusCode)
	}
}

func TestInvalidName(t *testing.T) {
	app, ws := newApp(t, authfake.Allow(permission.WorkspaceRead, permission.WorkspaceWrite))
	if res, _ := do(t, app, "POST", "/api/v1/workspaces/"+ws.ID.String()+"/keys", "alice", `{"name":""}`); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", res.StatusCode)
	}
}
