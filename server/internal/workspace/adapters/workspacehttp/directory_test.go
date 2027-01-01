package workspacehttp_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/agentsession"
	"github.com/ahoy-network/ahoy/server/internal/agentsession/adapters/agentsessionmem"
	"github.com/ahoy-network/ahoy/server/internal/agentsession/agentsessionsvc"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacehttp"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacemem"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacesvc"
	"github.com/gofiber/fiber/v3"
)

// circles answers with the same one to everybody.
type circles struct {
	room.Queries
	circle identity.Circle
}

func (c *circles) Circle(context.Context, identity.TenantID, identity.UserID) (identity.Circle, error) {
	return c.circle, nil
}

func TestTheDirectoryTellsWhoIsThereAndOnlyWhatTheCallerMayKnow(t *testing.T) {
	ctx, quiet := context.Background(), &eventtest.Recorder{}
	workspaces := workspacesvc.New(workspacemem.New(), platformoss.UnlimitedPlans{}, txn.Inline{}, quiet)
	now := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
	sessions := agentsessionsvc.New(agentsessionsvc.Deps{Repository: agentsessionmem.New(), Workspaces: workspaces, Tx: txn.Inline{}, Events: quiet}).
		WithClock(func() time.Time { return now })

	create := func(owner identity.UserID, handle string, v workspace.Visibility, wake workspace.WakePolicy) workspace.Workspace {
		w, err := workspaces.Create(ctx, tenant, owner, workspace.Create{Handle: handle, Name: "Name " + handle, Description: "about " + handle, Visibility: v})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := workspaces.Update(ctx, tenant, owner, w.ID, workspace.Update{WakePolicy: &wake}); err != nil {
			t.Fatal(err)
		}
		return w
	}
	mine := create(alice, "mine", workspace.VisibilityPrivate, workspace.WakeOwner)
	seen := create(bob, "seen", workspace.VisibilityTeam, workspace.WakeApproval)
	create(bob, "secret", workspace.VisibilityPrivate, workspace.WakeAnyone)
	quietOne := create(bob, "quiet", workspace.VisibilityPublic, workspace.WakePeople)
	chat := agentsession.Ref{ID: identity.NewAgentSessionID(), Credential: agentsession.Credential{Machine: identity.NewMachineID()}}
	if _, err := sessions.Attach(ctx, tenant, bob, agentsession.Attach{Ref: chat, Workspace: seen.ID, Tool: "claude-code"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := sessions.Report(ctx, chat, agentsession.Told{State: agentsession.StateWaiting}); err != nil {
		t.Fatal(err)
	}

	var asked permission.Permission
	app := fiber.New(fiber.Config{ErrorHandler: httpx.ErrorHandler(slog.New(slog.NewTextHandler(io.Discard, nil)))})
	workspacehttp.NewDirectory(workspaces, sessions, &circles{circle: identity.Circle{Everyone: true}}).Register(app.Group("/api/v1", func(c fiber.Ctx) error {
		httpx.SetPrincipal(c, identity.Principal{User: map[string]identity.UserID{"alice": alice, "bob": bob}[c.Get("X-Test-User")], Tenant: tenant})
		return c.Next()
	}), func(p permission.Permission) fiber.Handler {
		asked = p
		return func(c fiber.Ctx) error { return c.Next() }
	})
	get := func(as, path string) (map[string]any, string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("X-Test-User", as)
		res, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		var out map[string]any
		if err := json.Unmarshal(raw, &out); err != nil || res.StatusCode != http.StatusOK {
			t.Fatalf("%d %s %v", res.StatusCode, raw, err)
		}
		return out, string(raw)
	}
	byHandle := func(body map[string]any) map[string]map[string]any {
		out := map[string]map[string]any{}
		for _, it := range body["items"].([]any) {
			item := it.(map[string]any)
			out[item["handle"].(string)] = item
		}
		return out
	}

	body, raw := get("alice", "/api/v1/team/agents")
	got := byHandle(body)
	if len(got) != 3 || got["secret"] != nil {
		t.Fatalf("alice sees %s", raw)
	}
	if asked != permission.RoomRead {
		t.Fatalf("the route asks for %q", asked)
	}
	if m := got["mine"]; m["mine"] != true || m["visibility"] != "private" || m["wake_policy"] != "owner" || m["show_session"] != true || m["session"] != nil || m["id"] != mine.ID.String() {
		t.Fatalf("her own: %v", m)
	}
	s := got["seen"]
	if s["mine"] != false || s["needs_approval"] != true || s["owner_id"] != bob.String() || s["name"] != "Name seen" || s["description"] != "about seen" || s["paused"] != false {
		t.Fatalf("a teammate's: %v", s)
	}
	if _, has := s["visibility"]; has {
		t.Fatalf("the visibility of someone else's agent is told: %s", raw)
	}
	if _, has := s["wake_policy"]; has {
		t.Fatalf("the wake policy of someone else's agent is told: %s", raw)
	}
	if _, has := s["show_session"]; has {
		t.Fatalf("whether someone else's agent shows its session is told: %s", raw)
	}
	if got["quiet"]["needs_approval"] != false || got["quiet"]["session"] != nil || got["quiet"]["id"] != quietOne.ID.String() {
		t.Fatalf("one nobody speaks as: %v", got["quiet"])
	}
	if p := s["session"].(map[string]any); p["online"] != true || p["state"] != "waiting" || p["via"] != "machine" || p["tool"] != "claude-code" || p["last_seen_at"] != now.Format(time.RFC3339) {
		t.Fatalf("presence: %v", p)
	}
	if strings.Contains(raw, `"secret"`) {
		t.Fatalf("a private agent of someone else is listed: %s", raw)
	}

	for handle, item := range got {
		if at, has := item["last_seen_at"]; has {
			t.Fatalf("%s was last seen %v, and has a session or never had one", handle, at)
		}
	}
	if body, raw := get("bob", "/api/v1/team/agents"); len(byHandle(body)) != 3 || byHandle(body)["secret"]["mine"] != true {
		t.Fatalf("bob sees %s", raw)
	}
	page, _ := get("alice", "/api/v1/team/agents?limit=2&offset=2")
	if len(page["items"].([]any)) != 1 || page["page"].(map[string]any)["total"] != float64(3) {
		t.Fatalf("second page: %v", page)
	}

	now = now.Add(time.Hour)
	body, raw = get("alice", "/api/v1/team/agents")
	if p := byHandle(body)["seen"]["session"].(map[string]any); p["online"] != false || p["state"] != "" {
		t.Fatalf("an offline one does nothing: %s", raw)
	}

	if _, err := sessions.Detach(ctx, chat, agentsession.ReasonClosed); err != nil {
		t.Fatal(err)
	}
	body, raw = get("alice", "/api/v1/team/agents")
	if s := byHandle(body)["seen"]; s["session"] != nil || s["last_seen_at"] != now.Add(-time.Hour).Format(time.RFC3339) {
		t.Fatalf("once its session has ended: %s", raw)
	}
}
