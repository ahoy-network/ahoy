package authhttp_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/auth/adapters/authfake"
	"github.com/ahoy-network/ahoy/server/internal/auth/adapters/authhttp"
	"github.com/ahoy-network/ahoy/server/internal/auth/authmodule"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/platform"
	"github.com/ahoy-network/ahoy/server/internal/platform/platformmodule"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/gofiber/fiber/v3"
)

const publicURL = "https://app.test"

var (
	user = identity.NewUserID()
	org  = identity.NewOrganizationID()
)

type rig struct {
	app  *fiber.App
	idp  *authfake.Provider
	repo *authfake.Repository
}

func newRig(t *testing.T, perms ...permission.Permission) *rig {
	t.Helper()
	idp, repo := authfake.NewProvider(), authfake.NewRepository()
	box, err := secretbox.New(strings.Repeat("s", 40))
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	plat := platformmodule.New(platform.Tenant{ID: identity.NewTenantID(), Name: "Acme"})
	mod := authmodule.New(authmodule.Deps{
		Repository: repo, Tx: txn.Inline{}, Events: &eventtest.Recorder{}, Provider: idp, Verifier: authfake.Verifier{P: idp},
		Authorizer: authfake.Authorizer{FromPrincipal: true}, Tenants: plat.Tenants, Box: box, Log: log,
		SessionTTL: time.Hour, PostLogoutURL: publicURL + "/login",
		HTTP: authhttp.Options{PublicURL: publicURL, AllowedOrigins: []string{publicURL}, CookieSecure: true, Edition: "community"},
	})
	app := fiber.New(fiber.Config{ErrorHandler: httpx.ErrorHandler(log)})
	mod.HTTP.RegisterAuth(app)
	api := app.Group("/api/v1", mod.HTTP.Authenticate())
	mod.HTTP.RegisterAPI(api)
	api.Get("/needs-read", mod.HTTP.Guard()(permission.WorkspaceRead), func(c fiber.Ctx) error { return c.SendString("ok") })
	api.Post("/changes", func(c fiber.Ctx) error { return c.SendString("changed") })
	idp.Codes["code-1"] = authfake.Identity{User: user, Org: org, Email: "ann@acme.test", Name: "Ann", Permissions: perms}
	return &rig{app: app, idp: idp, repo: repo}
}

func (r *rig) do(t *testing.T, method, path string, headers map[string]string, cookies ...*http.Cookie) *http.Response {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	res, err := r.app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func cookieNamed(res *http.Response, name string) *http.Cookie {
	for _, c := range res.Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// signIn runs the whole /auth/login -> /auth/callback dance.
func (r *rig) signIn(t *testing.T) *http.Cookie {
	t.Helper()
	res := r.do(t, "GET", "/auth/login?next=/rooms", nil)
	if res.StatusCode != 303 {
		t.Fatalf("login: %d", res.StatusCode)
	}
	loc, _ := url.Parse(res.Header.Get("Location"))
	state := loc.Query().Get("state")
	loginCookie := cookieNamed(res, authhttp.LoginCookie)
	if state == "" || loginCookie == nil {
		t.Fatalf("login must set state and a login cookie: %v", res.Header)
	}
	res = r.do(t, "GET", "/auth/callback?code=code-1&state="+state, nil, loginCookie)
	if res.StatusCode != 303 || res.Header.Get("Location") != publicURL+"/rooms" {
		t.Fatalf("callback: %d -> %s", res.StatusCode, res.Header.Get("Location"))
	}
	session := cookieNamed(res, authhttp.SessionCookie)
	if session == nil || session.Value == "" {
		t.Fatal("callback must set the session cookie")
	}
	return session
}

func TestLoginCookieFlags(t *testing.T) {
	r := newRig(t)
	res := r.do(t, "GET", "/auth/login", nil)
	c := cookieNamed(res, authhttp.LoginCookie)
	if c == nil || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Path != "/auth" {
		t.Fatalf("login cookie flags wrong: %+v", c)
	}
	if strings.Contains(c.Value, "verifier") {
		t.Fatal("state must be sealed")
	}
}

func TestFullFlowAndMe(t *testing.T) {
	r := newRig(t, permission.WorkspaceRead, permission.AdminAccess)
	session := r.signIn(t)
	if !session.HttpOnly || !session.Secure || session.SameSite != http.SameSiteLaxMode || session.Path != "/" {
		t.Fatalf("session cookie flags wrong: %+v", session)
	}
	res := r.do(t, "GET", "/api/v1/me", nil, session)
	if res.StatusCode != 200 {
		t.Fatalf("me: %d", res.StatusCode)
	}
	var me authhttp.MeResponse
	_ = json.NewDecoder(res.Body).Decode(&me)
	if me.User.ID != user.String() || me.User.Email != "ann@acme.test" || me.Tenant.Name != "Acme" ||
		me.OrganizationID != org.String() || me.Edition != "community" {
		t.Fatalf("me: %+v", me)
	}
	if len(me.Permissions) != 2 || me.Permissions[0] != "ahoy:workspace:read" {
		t.Fatalf("permissions: %v", me.Permissions)
	}
	if res := r.do(t, "GET", "/api/v1/needs-read", nil, session); res.StatusCode != 200 {
		t.Fatalf("guarded route with permission: %d", res.StatusCode)
	}
}

func TestMePermissionsIsEmptyArrayNotNull(t *testing.T) {
	r := newRig(t)
	session := r.signIn(t)
	res := r.do(t, "GET", "/api/v1/me", nil, session)
	raw, _ := io.ReadAll(res.Body)
	if !strings.Contains(string(raw), `"permissions":[]`) {
		t.Fatalf("permissions must serialise as []: %s", raw)
	}
	if res := r.do(t, "GET", "/api/v1/needs-read", nil, session); res.StatusCode != 403 {
		t.Fatalf("guard without permission: %d", res.StatusCode)
	}
}

func TestUnauthenticatedIs401(t *testing.T) {
	r := newRig(t)
	if res := r.do(t, "GET", "/api/v1/me", nil); res.StatusCode != 401 {
		t.Fatalf("no credentials: %d", res.StatusCode)
	}
	bad := &http.Cookie{Name: authhttp.SessionCookie, Value: "forged"}
	res := r.do(t, "GET", "/api/v1/me", nil, bad)
	if res.StatusCode != 401 {
		t.Fatalf("forged cookie: %d", res.StatusCode)
	}
	if c := cookieNamed(res, authhttp.SessionCookie); c == nil || c.Value != "" {
		t.Fatal("an invalid session cookie should be cleared")
	}
}

func TestAnOutageDoesNotSignAnyoneOut(t *testing.T) {
	r := newRig(t)
	session := r.signIn(t)
	r.repo.FailFind = func() error { return errx.Internal("database down") }
	res := r.do(t, "GET", "/api/v1/me", nil, session)
	if res.StatusCode != 500 {
		t.Fatalf("during the outage: %d", res.StatusCode)
	}
	if c := cookieNamed(res, authhttp.SessionCookie); c != nil {
		t.Fatalf("the cookie of a session that may be valid was touched: %+v", c)
	}
	r.repo.FailFind = nil
	if res := r.do(t, "GET", "/api/v1/me", nil, session); res.StatusCode != 200 {
		t.Fatalf("after the outage: %d", res.StatusCode)
	}
}

func TestBearerAuthentication(t *testing.T) {
	r := newRig(t)
	r.idp.Tokens["api-token"] = authfake.Identity{User: user, Org: org, Permissions: []permission.Permission{permission.WorkspaceRead}}
	res := r.do(t, "GET", "/api/v1/needs-read", map[string]string{"Authorization": "Bearer api-token"})
	if res.StatusCode != 200 {
		t.Fatalf("bearer: %d", res.StatusCode)
	}
	if res := r.do(t, "GET", "/api/v1/me", map[string]string{"Authorization": "bearer api-token"}); res.StatusCode != 200 {
		t.Fatalf("scheme is case-insensitive: %d", res.StatusCode)
	}
	if res := r.do(t, "GET", "/api/v1/me", map[string]string{"Authorization": "Bearer nope"}); res.StatusCode != 401 {
		t.Fatalf("bad bearer: %d", res.StatusCode)
	}
	// bearer calls are not cookie-based: no Origin needed for POST
	if res := r.do(t, "POST", "/api/v1/changes", map[string]string{"Authorization": "Bearer api-token"}); res.StatusCode != 200 {
		t.Fatalf("bearer POST: %d", res.StatusCode)
	}
}

func TestCSRFOriginCheckOnCookieRequests(t *testing.T) {
	r := newRig(t)
	session := r.signIn(t)
	if res := r.do(t, "POST", "/api/v1/changes", nil, session); res.StatusCode != 403 {
		t.Fatalf("missing Origin: %d", res.StatusCode)
	}
	if res := r.do(t, "POST", "/api/v1/changes", map[string]string{"Origin": "https://evil.test"}, session); res.StatusCode != 403 {
		t.Fatalf("foreign Origin: %d", res.StatusCode)
	}
	if res := r.do(t, "POST", "/api/v1/changes", map[string]string{"Origin": publicURL}, session); res.StatusCode != 200 {
		t.Fatalf("allowed Origin: %d", res.StatusCode)
	}
	if res := r.do(t, "GET", "/api/v1/me", nil, session); res.StatusCode != 200 {
		t.Fatalf("safe methods need no Origin: %d", res.StatusCode)
	}
}

func TestCallbackFailures(t *testing.T) {
	r := newRig(t)
	loginRes := r.do(t, "GET", "/auth/login", nil)
	loginCookie := cookieNamed(loginRes, authhttp.LoginCookie)
	state := mustQuery(t, loginRes, "state")

	tests := []struct {
		name   string
		target string
		cookie *http.Cookie
		reason string
	}{
		{"provider error", "/auth/callback?error=access_denied&state=" + state, loginCookie, "denied"},
		{"no login cookie", "/auth/callback?code=code-1&state=" + state, nil, "expired"},
		{"tampered cookie", "/auth/callback?code=code-1&state=" + state, &http.Cookie{Name: authhttp.LoginCookie, Value: "AAAA"}, "expired"},
		{"state mismatch", "/auth/callback?code=code-1&state=other", loginCookie, "state"},
		{"unknown code", "/auth/callback?code=bad&state=" + state, loginCookie, "failed"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var cs []*http.Cookie
			if tc.cookie != nil {
				cs = append(cs, tc.cookie)
			}
			res := r.do(t, "GET", tc.target, nil, cs...)
			want := publicURL + "/login?error=" + tc.reason
			if res.StatusCode != 303 || res.Header.Get("Location") != want {
				t.Fatalf("got %d -> %s, want %s", res.StatusCode, res.Header.Get("Location"), want)
			}
			if cookieNamed(res, authhttp.SessionCookie) != nil {
				t.Fatal("no session on failure")
			}
		})
	}
}

func mustQuery(t *testing.T, res *http.Response, key string) string {
	t.Helper()
	u, err := url.Parse(res.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	return u.Query().Get(key)
}

func TestOpenRedirectIsRefused(t *testing.T) {
	for _, next := range []string{"https://evil.test", "//evil.test", "/\\evil.test", "evil"} {
		r := newRig(t)
		res := r.do(t, "GET", "/auth/login?next="+url.QueryEscape(next), nil)
		state := mustQuery(t, res, "state")
		res = r.do(t, "GET", "/auth/callback?code=code-1&state="+state, nil, cookieNamed(res, authhttp.LoginCookie))
		if got := res.Header.Get("Location"); got != publicURL+"/" {
			t.Errorf("next=%q redirected to %q", next, got)
		}
	}
}

func TestLogout(t *testing.T) {
	r := newRig(t)
	session := r.signIn(t)
	if res := r.do(t, "POST", "/auth/logout", nil, session); res.StatusCode != 403 {
		t.Fatalf("logout needs an allowed Origin: %d", res.StatusCode)
	}
	res := r.do(t, "POST", "/auth/logout", map[string]string{"Origin": publicURL}, session)
	if res.StatusCode != 200 {
		t.Fatalf("logout: %d", res.StatusCode)
	}
	var body map[string]string
	_ = json.NewDecoder(res.Body).Decode(&body)
	if !strings.HasPrefix(body["redirect"], "https://idp.test/logout") {
		t.Fatalf("redirect: %v", body)
	}
	if c := cookieNamed(res, authhttp.SessionCookie); c == nil || c.Value != "" {
		t.Fatal("session cookie must be cleared")
	}
	if res := r.do(t, "GET", "/api/v1/me", nil, session); res.StatusCode != 401 {
		t.Fatalf("the old cookie must stop working: %d", res.StatusCode)
	}
}
