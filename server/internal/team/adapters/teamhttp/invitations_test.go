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

func TestInvitations(t *testing.T) {
	boss, bob := identity.NewUserID(), identity.NewUserID()
	directory := teamfake.New(boss, bob)
	directory.Give(boss, permission.RoleOwner)
	now := time.Now().UTC()
	svc := teamsvc.New(teamsvc.Deps{
		Store: teammem.New(), Directory: directory, Enrollment: directory, Recruitment: directory, Tx: txn.Inline{}, Events: &eventtest.Recorder{},
	}).WithClock(func() time.Time { return now })
	tm, err := svc.Ensure(t.Context(), team.Team{Tenant: identity.NewTenantID(), Organization: identity.NewOrganizationID(), Name: "Acme", CreatedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range []identity.UserID{boss, bob} {
		if err := svc.Join(t.Context(), tm.Tenant, u, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	caller, guarded := bob, map[string]permission.Permission{}
	app := fiber.New(fiber.Config{Immutable: true, ErrorHandler: httpx.ErrorHandler(slog.New(slog.NewTextHandler(io.Discard, nil)))})
	h := teamhttp.New(svc, svc, svc, svc, svc)
	h.RegisterPublic(app.Group("/auth"))
	h.Register(app.Group("/api", func(c fiber.Ctx) error {
		httpx.SetPrincipal(c, identity.Principal{User: caller, Tenant: tm.Tenant})
		return c.Next()
	}), func(p permission.Permission) fiber.Handler {
		return func(c fiber.Ctx) error { guarded[c.Method()+" "+c.Route().Path] = p; return c.Next() }
	})
	call := func(want int, method, path, body string, out any) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		res, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		raw, _ := io.ReadAll(res.Body)
		if res.StatusCode != want {
			t.Fatalf("%s %s %s: %d %s, want %d", method, path, body, res.StatusCode, raw, want)
		}
		if out != nil {
			if err := json.Unmarshal(raw, out); err != nil {
				t.Fatalf("%s: %v", raw, err)
			}
		}
		return string(raw)
	}
	const invitations = "/api/team/invitations"

	if got := call(200, "GET", "/api/team/door", "", nil); got != `{"policy":"approval","paused":false}` {
		t.Fatalf("door: %s", got)
	}
	var proposal, link, decided teamhttp.Issued
	if raw := call(201, "POST", invitations+"/email", `{"email":"new@acme.test","note":"sales"}`, &proposal); proposal.State != "proposed" || strings.Contains(raw, "expires_at") {
		t.Fatalf("proposal: %s", raw)
	}
	call(403, "POST", invitations+"/link", `{}`, nil)
	call(400, "POST", invitations+"/email", `{"email":"nobody"}`, nil)

	caller = boss
	call(200, "POST", invitations+"/"+proposal.ID+"/decision", `{"approve":true}`, &decided)
	if decided.State != "open" || decided.Token == "" || decided.Delivery == "" {
		t.Fatalf("decided: %+v", decided)
	}
	call(200, "POST", invitations+"/"+proposal.ID+"/renew", "", nil)
	call(404, "POST", invitations+"/nothing/renew", "", nil)
	call(201, "POST", invitations+"/link", `{"days":1,"max_uses":2}`, &link)
	if link.MaxUses != 2 || link.Token == "" || link.Rooms == nil {
		t.Fatalf("link: %+v", link)
	}
	if raw := call(200, "GET", invitations, "", nil); strings.Contains(raw, link.Token) || strings.Count(raw, `"id"`) != 2 {
		t.Fatalf("list: %s", raw)
	}
	token := `{"token":"` + link.Token + `"}`
	var seen teamhttp.LinkPreview
	if call(200, "POST", "/auth/invitation/link/preview", token, &seen); seen.Team != "Acme" || seen.Slug != tm.Slug || seen.SignUp {
		t.Fatalf("preview: %+v", seen)
	}
	call(404, "POST", "/auth/invitation/link/preview", `{}`, nil)
	call(422, "POST", "/auth/invitation/link/signup", `{"token":"`+link.Token+`","email":"cat@acme.test"}`, nil)
	directory.Mail()
	now = now.Add(time.Minute)
	if got := call(204, "POST", "/auth/invitation/link/signup", `{"token":"`+link.Token+`","email":"cat@acme.test"}`, nil); got != "" {
		t.Fatalf("the token was told to whoever typed the address: %s", got)
	}

	call(400, "PUT", "/api/team/door", `{"policy":"anyone"}`, nil)
	call(204, "PUT", "/api/team/door", `{"policy":"admins","paused":true}`, nil)
	call(422, "POST", "/auth/invitation/link/preview", token, nil)
	call(204, "DELETE", invitations+"/"+link.ID, "", nil)

	for _, route := range []string{"PUT /api/team/door", "POST /api/team/invitations/:id/decision"} {
		if guarded[route] != permission.AdminAccess {
			t.Errorf("%s asks for %q", route, guarded[route])
		}
	}
}
