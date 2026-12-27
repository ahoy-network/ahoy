package agentsessionhttp_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/agentsession"
	"github.com/ahoy-network/ahoy/server/internal/agentsession/adapters/agentsessionhttp"
	"github.com/ahoy-network/ahoy/server/internal/agentsession/adapters/agentsessionmem"
	"github.com/ahoy-network/ahoy/server/internal/agentsession/agentsessionsvc"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacemem"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacesvc"
	"github.com/gofiber/fiber/v3"
)

func TestAPersonSeesOnlyTheirOwnSessions(t *testing.T) {
	ctx, quiet := context.Background(), &eventtest.Recorder{}
	tenant, ann, bob := identity.NewTenantID(), identity.NewUserID(), identity.NewUserID()
	workspaces := workspacesvc.New(workspacemem.New(), platformoss.UnlimitedPlans{}, txn.Inline{}, quiet)
	w, err := workspaces.Create(ctx, tenant, ann, workspace.Create{Handle: "backend", Name: "Backend"})
	if err != nil {
		t.Fatal(err)
	}
	svc := agentsessionsvc.New(agentsessionsvc.Deps{Repository: agentsessionmem.New(), Workspaces: workspaces, Tx: txn.Inline{}, Events: quiet})
	ref := agentsession.Ref{ID: identity.NewAgentSessionID(), Credential: agentsession.Credential{Machine: identity.NewMachineID()}}
	if _, err := svc.Attach(ctx, tenant, ann, agentsession.Attach{Ref: ref, Workspace: w.ID, Tool: "claude-code"}); err != nil {
		t.Fatal(err)
	}

	var asked permission.Permission
	app := fiber.New(fiber.Config{ErrorHandler: httpx.ErrorHandler(slog.New(slog.NewTextHandler(io.Discard, nil)))})
	agentsessionhttp.New(svc).Register(app.Group("/api/v1", func(c fiber.Ctx) error {
		httpx.SetPrincipal(c, identity.Principal{User: map[string]identity.UserID{"ann": ann, "bob": bob}[c.Get("X-Test-User")], Tenant: tenant})
		return c.Next()
	}), func(p permission.Permission) fiber.Handler {
		asked = p
		return func(c fiber.Ctx) error { return c.Next() }
	})
	list := func(as string) (agentsessionhttp.List, string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/agent-sessions", nil)
		req.Header.Set("X-Test-User", as)
		res, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		var out agentsessionhttp.List
		if err := json.Unmarshal(raw, &out); err != nil || res.StatusCode != http.StatusOK {
			t.Fatalf("%d %s %v", res.StatusCode, raw, err)
		}
		return out, string(raw)
	}

	got, raw := list("ann")
	if len(got.Items) != 1 || got.Items[0].WorkspaceID != w.ID.String() || !got.Items[0].Online || got.Items[0].Tool != "claude-code" {
		t.Fatalf("ann sees %s", raw)
	}
	if got.Items[0].Via != "machine" || got.Items[0].LastSeenAt.IsZero() || !got.Items[0].LastSeenAt.Equal(got.Items[0].AttachedAt) {
		t.Fatalf("how ann sees it: %s", raw)
	}
	if strings.Contains(raw, ref.ID.String()) {
		t.Fatalf("the id of the session is told: %s", raw)
	}
	if got, raw := list("bob"); len(got.Items) != 0 || !strings.Contains(raw, `"items":[]`) {
		t.Fatalf("bob sees %s", raw)
	}
	if asked != permission.WorkspaceRead {
		t.Fatalf("the route asks for %q", asked)
	}
}
