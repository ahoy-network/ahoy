package teamhttp_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teamfake"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teamhttp"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teammem"
	"github.com/ahoy-network/ahoy/server/internal/team/teamsvc"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/gofiber/fiber/v3"
)

func TestMembers(t *testing.T) {
	boss, admin, bob := identity.NewUserID(), identity.NewUserID(), identity.NewUserID()
	directory := teamfake.New(boss, admin, bob)
	directory.Give(boss, permission.RoleOwner)
	directory.Give(admin, permission.RoleAdmin)
	svc := teamsvc.New(teamsvc.Deps{Store: teammem.New(), Directory: directory, Enrollment: directory, Recruitment: directory, Tx: txn.Inline{}, Events: &eventtest.Recorder{}})
	tm, err := svc.Ensure(t.Context(), team.Team{Tenant: identity.NewTenantID(), Organization: identity.NewOrganizationID(), Name: "Acme", CreatedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	caller := boss
	app := fiber.New(fiber.Config{Immutable: true, ErrorHandler: httpx.ErrorHandler(slog.New(slog.NewTextHandler(io.Discard, nil)))})
	guarded := map[string]permission.Permission{}
	teamhttp.New(svc, svc, svc, svc, svc).Register(app.Group("/api/v1", func(c fiber.Ctx) error {
		httpx.SetPrincipal(c, identity.Principal{User: caller, Tenant: tm.Tenant})
		return c.Next()
	}), func(p permission.Permission) fiber.Handler {
		return func(c fiber.Ctx) error { guarded[c.Method()+" "+c.Route().Path] = p; return c.Next() }
	})
	do := func(method, path, body string) (int, string) {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		res, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		raw, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(raw)
	}
	manageable := func() map[string]bool {
		t.Helper()
		code, raw := do("GET", "/team/members", "")
		var body struct{ Items []teamhttp.Member }
		if err := json.Unmarshal([]byte(raw), &body); err != nil || code != 200 {
			t.Fatalf("members: %d %s", code, raw)
		}
		out := map[string]bool{}
		for _, m := range body.Items {
			out[m.UserID] = m.Manageable
		}
		return out
	}
	if got := manageable(); len(got) != 3 || got[boss.String()] || !got[admin.String()] || !got[bob.String()] {
		t.Fatalf("the owner: %v", got)
	}
	caller = admin
	if got := manageable(); got[boss.String()] || got[admin.String()] || !got[bob.String()] {
		t.Fatalf("an administrator: %v", got)
	}
	for _, c := range []struct {
		method, path, body string
		want               int
	}{
		{"PATCH", "/team", `{"name":""}`, 400},
		{"PATCH", "/team", `{"name":"Acme Labs"}`, 204},
		{"PATCH", "/team/members/" + bob.String(), `{"role":"owner"}`, 400},
		{"PATCH", "/team/members/" + bob.String(), `{"role":"admin"}`, 204},
		{"PATCH", "/team/members/" + bob.String(), `{"role":"member"}`, 403},
		{"PATCH", "/team/members/nobody", `{"role":"member"}`, 400},
		{"DELETE", "/team/members/" + boss.String(), "", 403},
		{"DELETE", "/team/members/" + identity.NewUserID().String(), "", 404},
		{"POST", "/team/leave", `{"heir":"nobody"}`, 400},
		{"POST", "/team/leave", `{}`, 204},
	} {
		if got, body := do(c.method, c.path, c.body); got != c.want {
			t.Errorf("%s %s %s: %d %s, want %d", c.method, c.path, c.body, got, body, c.want)
		}
	}
	for route, want := range map[string]permission.Permission{
		"PATCH /api/v1/team": permission.AdminAccess, "PATCH /api/v1/team/members/:user": permission.AdminAccess, "DELETE /api/v1/team/members/:user": permission.AdminAccess,
	} {
		if guarded[route] != want {
			t.Errorf("%s asks for %q", route, guarded[route])
		}
	}
}
