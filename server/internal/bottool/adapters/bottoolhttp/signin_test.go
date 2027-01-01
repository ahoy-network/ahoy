package bottoolhttp_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/bottool/adapters/bottoolhttp"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
	"github.com/gofiber/fiber/v3"
)

const home = "https://ahoy.test"

// signing answers for the service.
type signing struct {
	bottool.Commands
	attempt bottool.Attempt
	back    []bottool.Return
	fails   error
}

func (s *signing) SignIn(_ context.Context, tenant identity.TenantID, owner identity.UserID, bot identity.WorkspaceID, id identity.BotToolID, mode bottool.Mode) (bottool.Attempt, string, error) {
	s.attempt = bottool.Attempt{State: "st", Verifier: "very-secret", Tenant: tenant, User: owner, Bot: bot, Tool: id, Mode: mode, EndsAt: time.Now().Add(time.Minute)}
	return s.attempt, "https://id.test/authorize?state=st", nil
}

func (s *signing) Finish(_ context.Context, a bottool.Attempt, r bottool.Return) error {
	if a.Verifier != s.attempt.Verifier || a.Bot != s.attempt.Bot || a.Tool != s.attempt.Tool || a.User != s.attempt.User || a.Mode != s.attempt.Mode {
		return errx.Validation("it is another attempt")
	}
	s.back = append(s.back, r)
	return s.fails
}

func TestTheBrowserComesBackToTheBot(t *testing.T) {
	box, err := secretbox.New(strings.Repeat("s", 32))
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	svc := &signing{}
	h := bottoolhttp.New(svc, nil, bottoolhttp.Options{PublicURL: home, Box: box, Secure: true, Log: log})
	app := fiber.New(fiber.Config{ErrorHandler: httpx.ErrorHandler(log)})
	h.RegisterPublic(app.Group("/auth"))
	api := app.Group(httpx.TeamAPI, func(c fiber.Ctx) error {
		httpx.SetPrincipal(c, identity.Principal{User: identity.NewUserID(), Tenant: identity.NewTenantID()})
		return c.Next()
	})
	h.Register(api, func(permission.Permission) fiber.Handler { return func(c fiber.Ctx) error { return c.Next() } })
	do := func(method, path string, cookie *http.Cookie) (*http.Response, string) {
		t.Helper()
		req := httptest.NewRequest(method, path, nil)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		res, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		return res, string(raw)
	}
	bot, tool := identity.NewWorkspaceID().String(), identity.NewBotToolID().String()
	begin := func() *http.Cookie {
		t.Helper()
		res, raw := do(http.MethodPost, "/api/v1/s/acme/workspaces/"+bot+"/tools/"+tool+"/sign-in", nil)
		if res.StatusCode != http.StatusOK || raw != `{"url":"https://id.test/authorize?state=st"}` || len(res.Cookies()) != 1 {
			t.Fatalf("%d %s", res.StatusCode, raw)
		}
		c := res.Cookies()[0]
		if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Path != "/auth/tools" || c.MaxAge > 60 || strings.Contains(c.Value, "secret") {
			t.Errorf("the cookie is %+v", c)
		}
		return c
	}
	lands := func(query, want string, cookie *http.Cookie) {
		t.Helper()
		res, raw := do(http.MethodGet, "/auth/tools/callback?"+query, cookie)
		q := url.Values{"tool": {tool}, "sign_in": {want}}
		if at := home + "/s/acme/agents/" + bot + "/settings?" + q.Encode(); res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != at {
			t.Errorf("%s: %d %q %s", query, res.StatusCode, res.Header.Get("Location"), raw)
		}
		if len(res.Cookies()) != 1 || res.Cookies()[0].Value != "" {
			t.Errorf("the attempt stays: %v", res.Cookies())
		}
	}

	lands("code=c&state=st&iss=https%3A%2F%2Fid.test", "ok", begin())
	if len(svc.back) != 1 || svc.back[0] != (bottool.Return{State: "st", Code: "c", Issuer: "https://id.test"}) {
		t.Errorf("it came back with %+v", svc.back)
	}
	lands("error=access_denied&error_description=%3Cscript%3E", "denied", begin())
	lands("error=server_error", "failed", begin())
	if len(svc.back) != 1 {
		t.Error("a refusal is taken for a sign-in")
	}
	svc.fails = errx.Business("no")
	lands("code=c&state=st", "failed", begin())

	// The link of someone else does nothing in this browser.
	for name, cookie := range map[string]*http.Cookie{"none": nil, "one that is not ours": {Name: "ahoy_tool", Value: "x"}} {
		before := len(svc.back)
		if res, _ := do(http.MethodGet, "/auth/tools/callback?code=c&state=st", cookie); res.StatusCode != http.StatusBadRequest || len(svc.back) != before {
			t.Errorf("with %s: %d", name, res.StatusCode)
		}
	}
}
