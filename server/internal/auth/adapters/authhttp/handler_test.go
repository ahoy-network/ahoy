package authhttp_test

import (
	"context"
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
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teamfake"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teammem"
	"github.com/ahoy-network/ahoy/server/internal/team/teammodule"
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

	teams     team.Commands
	inviting  team.Inviting
	directory *teamfake.Directory
	home      team.Team
}

// founders let only user create teams.
type founders struct{}

func (founders) Allow(_ context.Context, who identity.UserID) error {
	if who != user {
		return errx.Forbidden("no")
	}
	return nil
}

func newRig(t *testing.T, perms ...permission.Permission) *rig {
	t.Helper()
	idp, repo := authfake.NewProvider(), authfake.NewRepository()
	box, err := secretbox.New(strings.Repeat("s", 40))
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	directory := teamfake.New(user)
	teams := teammodule.New(teammodule.Deps{Store: teammem.New(), Directory: directory, Enrollment: directory, Recruitment: directory, Founders: founders{}, Tx: txn.Inline{}, Events: &eventtest.Recorder{}})
	home, err := teams.Commands.Ensure(t.Context(), team.Team{Tenant: identity.NewTenantID(), Organization: org, Name: "Acme", CreatedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	mod := authmodule.New(authmodule.Deps{
		Repository: repo, Tx: txn.Inline{}, Events: &eventtest.Recorder{}, Provider: idp, Verifier: authfake.Verifier{P: idp},
		Authorizer: authfake.Authorizer{FromPrincipal: true}, Tenants: teams.Tenants, Places: teams.Places, Teams: teams.Commands, Joining: teams.Joining, Box: box, Log: log,
		SessionTTL: time.Hour, PostLogoutURL: publicURL + "/login",
		HTTP: authhttp.Options{PublicURL: publicURL, AllowedOrigins: []string{publicURL}, CookieSecure: true, Edition: "community"},
	})
	app := fiber.New(fiber.Config{ErrorHandler: httpx.ErrorHandler(log)})
	mod.HTTP.RegisterAuth(app)
	mod.HTTP.RegisterAccount(app, func(_ context.Context, tenant identity.TenantID, who identity.UserID) (authhttp.Glance, error) {
		if who != user {
			return authhttp.Glance{}, errx.Internal("of someone else")
		}
		if tenant == home.Tenant {
			return authhttp.Glance{Pending: 3}, nil
		}
		return authhttp.Glance{Logo: "v1"}, nil
	}, func(context.Context, identity.TenantID) (string, error) { return "data:logo", nil })
	for _, prefix := range []string{httpx.TeamAPI, httpx.API} {
		api := app.Group(prefix, mod.HTTP.Authenticate())
		mod.HTTP.RegisterAPI(api)
		api.Get("/needs-read", mod.HTTP.Guard()(permission.WorkspaceRead), func(c fiber.Ctx) error { return c.SendString("ok") })
		api.Get("/needs-admin", mod.HTTP.Guard()(permission.AdminAccess), func(c fiber.Ctx) error { return c.SendString("ok") })
		api.Post("/changes", func(c fiber.Ctx) error {
			httpx.SetLocation(c, "/changes/1")
			return c.SendString("changed")
		})
	}
	idp.Codes["code-1"] = authfake.Identity{User: user, Org: org, Email: "ann@acme.test", Name: "Ann", Permissions: perms}
	inviting, ok := teams.Commands.(team.Inviting)
	if !ok {
		t.Fatal("no invitations")
	}
	return &rig{app: app, idp: idp, repo: repo, teams: teams.Commands, inviting: inviting, directory: directory, home: home}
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

func (r *rig) addTeam(t *testing.T, name string) team.Team {
	t.Helper()
	tm, err := r.teams.Ensure(t.Context(), team.Team{
		Tenant: identity.NewTenantID(), Organization: identity.NewOrganizationID(), Name: name, CreatedAt: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return tm
}

func (r *rig) status(t *testing.T, path string, session *http.Cookie) int {
	t.Helper()
	return r.do(t, "GET", path, nil, session).StatusCode
}

func TestOneSessionServesEveryTeam(t *testing.T) {
	r := newRig(t, permission.WorkspaceRead, permission.AdminAccess)
	session, labs := r.signIn(t), r.addTeam(t, "Labs")

	for path, want := range map[string]team.Team{"/api/v1/me": r.home, "/api/v1/s/acme/me": r.home, "/api/v1/s/labs/me": labs} {
		res := r.do(t, "GET", path, nil, session)
		var me authhttp.MeResponse
		_ = json.NewDecoder(res.Body).Decode(&me)
		if res.StatusCode != 200 || me.Tenant.ID != want.Tenant.String() || me.Tenant.Slug != want.Slug ||
			me.Tenant.Name != want.Name || me.OrganizationID != want.Organization.String() || me.User.Email != "ann@acme.test" {
			t.Errorf("%s: %d %+v", path, res.StatusCode, me)
		}
	}

	// The token makes her an administrator of the team she signed in to, and of
	// no other: teamfake says she is a member.
	for path, want := range map[string]int{
		"/api/v1/s/acme/needs-admin": 200, "/api/v1/s/labs/needs-admin": 403, "/api/v1/s/labs/needs-read": 200,
	} {
		if got := r.status(t, path, session); got != want {
			t.Errorf("%s: %d, want %d", path, got, want)
		}
	}

	res := r.do(t, "GET", "/api/v1/account", nil, session)
	var account authhttp.AccountResponse
	_ = json.NewDecoder(res.Body).Decode(&account)
	if res.StatusCode != 200 || account.User.ID != user.String() || len(account.Teams) != 2 {
		t.Fatalf("account: %d %+v", res.StatusCode, account)
	}
	for path, want := range map[string]string{"/api/v1/changes": "/api/v1/changes/1", "/api/v1/s/labs/changes": "/api/v1/s/labs/changes/1"} {
		res := r.do(t, "POST", path, map[string]string{"Origin": publicURL}, session)
		if got := res.Header.Get("Location"); res.StatusCode != 200 || got != want {
			t.Errorf("%s: %d %q", path, res.StatusCode, got)
		}
	}
}

func TestNobodyEntersATeamTheyAreNotIn(t *testing.T) {
	r := newRig(t, permission.WorkspaceRead)
	session, labs := r.signIn(t), r.addTeam(t, "Labs")

	if got := r.status(t, "/api/v1/s/nothing/me", session); got != 404 {
		t.Errorf("a team that does not exist: %d", got)
	}
	if res := r.do(t, "GET", "/api/v1/s/labs/me", nil); res.StatusCode != 401 {
		t.Errorf("without a session: %d", res.StatusCode)
	}
	if got := r.status(t, "/api/v1/s/labs/me", session); got != 200 {
		t.Fatalf("a member: %d", got)
	}
	leave := func(tm team.Team) error {
		r.directory.Add(user) // one directory stands for every team
		r.directory.Add(identity.NewUserID())
		err := r.teams.Leave(t.Context(), tm.Tenant, user, team.Leave{})
		r.directory.Add(user)
		return err
	}
	if err := leave(labs); err != nil {
		t.Fatal(err)
	}
	if got := r.status(t, "/api/v1/s/labs/me", session); got != 404 {
		t.Errorf("after leaving: %d", got)
	}
	if got := r.status(t, "/api/v1/s/acme/me", session); got != 200 {
		t.Errorf("the other team: %d", got)
	}

	// Out of the team she signed in to, whatever its token still says.
	for _, step := range []error{
		r.teams.Join(t.Context(), r.home.Tenant, user, time.Now()), leave(r.home),
		r.teams.Join(t.Context(), labs.Tenant, user, time.Now().Add(time.Minute)),
	} {
		if step != nil {
			t.Fatal(step)
		}
	}
	for path, want := range map[string]int{"/api/v1/me": 404, "/api/v1/s/acme/me": 404, "/api/v1/s/labs/me": 200, "/api/v1/account": 200} {
		if got := r.status(t, path, session); got != want {
			t.Errorf("%s: %d, want %d", path, got, want)
		}
	}
}

func TestAnUnknownPlaceRefuses(t *testing.T) {
	r := newRig(t, permission.WorkspaceRead)
	session := r.signIn(t)
	r.addTeam(t, "Labs")
	r.directory.Fail(errx.External("down"))
	if got := r.status(t, "/api/v1/s/labs/me", session); got < 500 {
		t.Errorf("the provider is down: %d", got)
	}
	if got := r.status(t, "/api/v1/s/acme/me", session); got != 200 {
		t.Errorf("the team of the token needs no provider: %d", got)
	}
}

func TestATokenOfAnotherOrganizationIsRefused(t *testing.T) {
	r := newRig(t)
	for name, tc := range map[string]struct {
		org  identity.OrganizationID
		want int
	}{"a team": {org, 200}, "no team of Ahoy": {identity.NewOrganizationID(), 401}} {
		r.idp.Tokens[name] = authfake.Identity{User: user, Org: tc.org}
		if res := r.do(t, "GET", "/api/v1/me", map[string]string{"Authorization": "Bearer " + name}); res.StatusCode != tc.want {
			t.Errorf("%s: %d, want %d", name, res.StatusCode, tc.want)
		}
	}
}

func TestCreateTeam(t *testing.T) {
	r := newRig(t, permission.WorkspaceRead)
	session := r.signIn(t)
	post := func(body string, headers map[string]string) *http.Response {
		t.Helper()
		req := httptest.NewRequest("POST", "/api/v1/account/teams", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		req.AddCookie(session)
		res, err := r.app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	if res := post(`{"name":"Labs"}`, nil); res.StatusCode != 403 {
		t.Fatalf("from another site: %d", res.StatusCode)
	}
	ours := map[string]string{"Origin": publicURL}
	if res := post(`{"name":" "}`, ours); res.StatusCode != 400 {
		t.Fatalf("without a name: %d", res.StatusCode)
	}
	res := post(`{"name":"Labs"}`, ours)
	var made authhttp.MeTenant
	_ = json.NewDecoder(res.Body).Decode(&made)
	if res.StatusCode != 201 || made.Slug != "labs" || made.Name != "Labs" {
		t.Fatalf("%d %+v", res.StatusCode, made)
	}
	if got := r.status(t, "/api/v1/s/labs/me", session); got != 200 {
		t.Fatalf("enter it: %d", got)
	}
	var account authhttp.AccountResponse
	_ = json.NewDecoder(r.do(t, "GET", "/api/v1/account", nil, session).Body).Decode(&account)
	if !account.MayCreate || len(account.Teams) == 0 {
		t.Fatalf("account: %+v", account)
	}
}

func TestANewRoleWinsOverTheToken(t *testing.T) {
	r := newRig(t, permission.WorkspaceRead, permission.AdminAccess)
	session, boss := r.signIn(t), identity.NewUserID()
	r.directory.Add(boss)
	r.directory.Give(boss, permission.RoleOwner)
	r.directory.Give(user, permission.RoleAdmin)
	if err := r.teams.Join(t.Context(), r.home.Tenant, user, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := r.status(t, "/api/v1/needs-admin", session); got != 200 {
		t.Fatalf("before: %d", got)
	}
	if err := r.teams.ChangeRole(t.Context(), r.home.Tenant, boss, user, team.ChangeRole{Role: permission.RoleMember}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/v1/needs-admin", "/api/v1/s/acme/needs-admin"} {
		if got := r.status(t, path, session); got != 403 {
			t.Errorf("%s with the token of an administrator: %d", path, got)
		}
	}
}

func TestWhatWaitsInEachTeam(t *testing.T) {
	r := newRig(t)
	session := r.signIn(t)
	if res := r.do(t, "GET", "/api/v1/account/teams", nil); res.StatusCode != 401 {
		t.Fatalf("without a session: %d", res.StatusCode)
	}
	labs, err := r.teams.Create(t.Context(), team.Visitor{User: user}, team.Create{Name: "Labs"})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.teams.Join(t.Context(), r.home.Tenant, user, time.Now()); err != nil {
		t.Fatal(err)
	}
	var got struct{ Items []authhttp.TeamGlance }
	_ = json.NewDecoder(r.do(t, "GET", "/api/v1/account/teams", nil, session).Body).Decode(&got)
	want := map[string]authhttp.TeamGlance{
		labs.Tenant.String():   {ID: labs.Tenant.String(), Logo: "v1"},
		r.home.Tenant.String(): {ID: r.home.Tenant.String(), Pending: 3},
	}
	if len(got.Items) != 2 || got.Items[0] != want[got.Items[0].ID] || got.Items[1] != want[got.Items[1].ID] {
		t.Fatalf("%+v", got.Items)
	}
}

func TestJoiningFromTheAccount(t *testing.T) {
	r := newRig(t)
	session, boss := r.signIn(t), identity.NewUserID()
	call := func(method, path, body string, cookies ...*http.Cookie) (int, string) {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1/account"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", publicURL)
		for _, c := range cookies {
			req.AddCookie(c)
		}
		res, err := r.app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(raw)
	}
	for _, c := range []struct {
		method, path, body string
		want               int
	}{
		{"POST", "/join", `{`, 400}, {"POST", "/join", `{"token":"unknown"}`, 404},
		{"POST", "/invitations/nothing", `{"accept":true}`, 404}, {"POST", "/invitations/" + identity.NewInvitationID().String(), `{"accept":true}`, 404},
	} {
		if got, body := call(c.method, c.path, c.body, session); got != c.want {
			t.Errorf("%s %s: %d %s, want %d", c.path, c.body, got, body, c.want)
		}
		if got, _ := call(c.method, c.path, c.body); got != 401 {
			t.Errorf("%s without a session: %d", c.path, got)
		}
	}
	if got, body := call("GET", "/invitations", "", session); got != 200 || body != `{"items":[]}` {
		t.Fatalf("%d %s", got, body)
	}

	r.directory.Add(boss)
	r.directory.Give(boss, permission.RoleOwner)
	if err := r.teams.Join(t.Context(), r.home.Tenant, boss, time.Now()); err != nil {
		t.Fatal(err)
	}
	link, err := r.inviting.InviteByLink(t.Context(), r.home.Tenant, boss, team.InviteByLink{})
	if err != nil {
		t.Fatal(err)
	}
	if got, body := call("POST", "/join", `{"token":"`+link.Token+`"}`, session); got != 200 || !strings.Contains(body, `"slug":"acme"`) {
		t.Fatalf("%d %s", got, body)
	}
}
