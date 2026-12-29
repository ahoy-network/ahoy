package e2e_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Abraxas-365/iamkit/sdk/iamclient"
	"github.com/ahoy-network/ahoy/server/internal/bootstrap"
	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/gofiber/fiber/v3"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// iamkit reads how each app describes itself, so this test needs the internet.
const (
	claudeApp    = "https://claude.ai/oauth/mcp-oauth-client-metadata"
	claudeReturn = "https://claude.ai/api/mcp/auth_callback"
	otherApp     = "https://claude.ai/oauth/claude-code-client-metadata"
	otherReturn  = "http://localhost/callback"
	appVerifier  = "an-app-keeps-this-to-itself-until-it-asks-for-the-token"
)

func askFor(iamURL, client, back, scope string) string {
	sum := sha256.Sum256([]byte(appVerifier))
	q := url.Values{
		"response_type": {"code"}, "client_id": {client}, "redirect_uri": {back}, "state": {"state-of-the-app"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"}, "resource": {publicURL + "/mcp"},
	}
	if scope != "" {
		q.Set("scope", scope)
	}
	return iamURL + "/oauth/authorize?" + q.Encode()
}

type appTokens struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
}

func exchange(t *testing.T, iamURL string, form url.Values) appTokens {
	t.Helper()
	form.Set("client_id", claudeApp)
	form.Set("resource", publicURL+"/mcp")
	res, err := http.PostForm(iamURL+"/oauth/token", form)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(res.Body)
	var out appTokens
	if err := json.Unmarshal(raw, &out); err != nil || res.StatusCode != 200 || out.Access == "" || out.Refresh == "" {
		t.Fatalf("token: %d %s", res.StatusCode, raw)
	}
	return out
}

// signInFromClaude is what happens after someone pastes the address in Claude.
// It returns the page where they agree, empty when they had agreed before.
func signInFromClaude(t *testing.T, iamURL, scope string) (appTokens, string) {
	t.Helper()
	b := newBrowser(t)
	p, agreed := b.signInAt(b.do("GET", askFor(iamURL, claudeApp, claudeReturn, scope), nil).Location, ownerEmail, ownerPassword), ""
	if strings.Contains(p.Location, "/hosted/consent") {
		asks := b.do("GET", p.Location, nil)
		agreed = asks.Body
		p = b.do("POST", iamURL+"/hosted/consent", url.Values{"ticket": {asks.field("ticket")}, "decision": {"allow"}})
	}
	back, err := url.Parse(p.Location)
	if err != nil || !strings.HasPrefix(p.Location, claudeReturn) || back.Query().Get("code") == "" {
		t.Fatalf("back in Claude: %d %s %s", p.Status, p.Location, p.Body)
	}
	return exchange(t, iamURL, url.Values{
		"grant_type": {"authorization_code"}, "code": {back.Query().Get("code")}, "redirect_uri": {claudeReturn}, "code_verifier": {appVerifier},
	}), agreed
}

// TestAppsAgainstRealIamkit connects Claude, as it describes itself, by signing
// in with the account.
func TestAppsAgainstRealIamkit(t *testing.T) {
	bin, iamAdmin, ahoyAdmin := gate(t)
	ctx, log := context.Background(), slog.New(slog.NewTextHandler(io.Discard, nil))
	iamURL, mgmt := startIamkit(t, bin, freshDatabase(t, iamAdmin, "iamkit_apps"))
	keyFile := filepath.Join(t.TempDir(), "mgmt.json")
	if err := os.WriteFile(keyFile, []byte(fmt.Sprintf(`{"management_key":%q}`, mgmt)), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := ahoyConfig(iamURL, freshDatabase(t, ahoyAdmin, "ahoy_apps"), keyFile)
	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := database.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	r, err := bootstrap.Provision(ctx, cfg, pool, log)
	if err != nil {
		t.Fatal(err)
	}
	env := iamclient.New(iamURL, mgmt).Environment(r.EnvironmentID)

	// ── Whoever was in the team before apps existed may use them too ───
	ann, err := env.CreateUser(ctx, iamclient.CreateUser{Email: "ann@ahoy.test", Name: "Ann", Password: ownerPassword})
	if err != nil {
		t.Fatal(err)
	}
	if err := env.AddMember(ctx, iamclient.Membership{OrganizationID: r.OrganizationID, UserID: ann.ID}); err != nil {
		t.Fatal(err)
	}
	if err := env.AssignRole(ctx, iamclient.RoleAssignment{OrganizationID: r.OrganizationID, UserID: ann.ID, RoleID: r.Roles[permission.RoleMember]}); err != nil {
		t.Fatal(err)
	}
	setup := func() string {
		t.Helper()
		protected, err := env.ProtectedResources(ctx)
		if err != nil {
			t.Fatal(err)
		}
		let, err := env.OAuthClientAllowlist(ctx, "", iamclient.Page{Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		held, err := env.RoleAssignments(ctx)
		if err != nil {
			t.Fatal(err)
		}
		may := 0
		for _, h := range held {
			if h.RoleID == r.Apps.RoleID {
				may++
			}
		}
		raw, _ := json.Marshal([]any{protected, let.Items, may})
		return string(raw)
	}
	if again, err := bootstrap.Provision(ctx, cfg, pool, log); err != nil || again.Apps != r.Apps {
		t.Fatalf("provisioning again: %+v %v", again.Apps, err)
	}
	before := setup()
	if !strings.HasSuffix(before, ",2]") {
		t.Fatalf("the owner and Ann may use apps: %s", before)
	}
	if _, err := bootstrap.Provision(ctx, cfg, pool, log); err != nil || setup() != before {
		t.Fatalf("provisioning twice changed something: %v\n%s\n%s", err, before, setup())
	}

	app, err := bootstrap.New(ctx, cfg, log)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = app.Fiber.Listener(ln, fiber.ListenConfig{DisableStartupMessage: true}) }()
	base := "http://" + ln.Addr().String()
	var session []*http.Cookie
	ask := func(method, path, token, body string) (*http.Response, string) {
		t.Helper()
		req, _ := http.NewRequestWithContext(ctx, method, base+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", publicURL)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		} else {
			for _, c := range session {
				req.AddCookie(c)
			}
		}
		res, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		raw, _ := io.ReadAll(res.Body)
		return res, string(raw)
	}
	chat := func(token string) *mcp.ClientSession {
		t.Helper()
		s, err := mcp.NewClient(&mcp.Implementation{Name: "claude-ai", Version: "1"}, nil).Connect(ctx, &mcp.StreamableClientTransport{
			Endpoint: base + "/mcp", HTTPClient: &http.Client{Transport: withKey(token)}, MaxRetries: -1}, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		return s
	}
	use := func(s *mcp.ClientSession, tool string, args map[string]any) (string, bool) {
		t.Helper()
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
		if res.IsError {
			return res.Content[0].(*mcp.TextContent).Text, false
		}
		raw, _ := json.Marshal(res.StructuredContent)
		return string(raw), true
	}

	// ── The app learns by itself where to sign in ──────────────────────
	res, _ := ask("POST", "/mcp", "", `{}`)
	where := publicURL + "/.well-known/oauth-protected-resource/mcp"
	if res.StatusCode != 401 || !strings.Contains(res.Header.Get("WWW-Authenticate"), `resource_metadata="`+where+`"`) {
		t.Fatalf("without a token: %d %v", res.StatusCode, res.Header)
	}
	for _, path := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp"} {
		var doc struct {
			Resource string   `json:"resource"`
			Servers  []string `json:"authorization_servers"`
			Scopes   []string `json:"scopes_supported"`
		}
		res, raw := ask("GET", path, "", "")
		if err := json.Unmarshal([]byte(raw), &doc); err != nil || res.StatusCode != 200 || doc.Resource != publicURL+"/mcp" ||
			len(doc.Servers) != 1 || doc.Servers[0] != iamURL || len(doc.Scopes) != 1 || doc.Scopes[0] != r.Apps.Permission {
			t.Fatalf("%s: %d %s", path, res.StatusCode, raw)
		}
	}

	// ── Signing in, agreeing and calling a tool ────────────────────────
	tokens, agreed := signInFromClaude(t, iamURL, "") // it asks for nothing in particular
	if !strings.Contains(agreed, "Read and write in Ahoy as your agent") || !strings.Contains(agreed, "claude.ai") {
		t.Fatalf("the page where they agree: %s", agreed)
	}
	if text, ok := use(chat(tokens.Access), "whoami", nil); ok || !strings.Contains(text, "has not opened Ahoy yet") {
		t.Fatalf("before the person ever opened Ahoy: %v %s", ok, text)
	}
	if res, _ := ask("GET", "/api/v1/me", tokens.Access, ""); res.StatusCode != 401 {
		t.Fatalf("the token of an app is only for /mcp: %d", res.StatusCode)
	}

	login, _ := ask("GET", "/auth/login", "", "")
	back := newBrowser(t).hostedLogin(login.Header.Get("Location"), ownerEmail, ownerPassword)
	session = login.Cookies()
	cb, _ := ask("GET", "/auth/callback?"+back.RawQuery, "", "")
	session = cb.Cookies()
	first := chat(tokens.Access)
	eventually(t, "the person to have a profile", func() bool { _, ok := use(first, "whoami", nil); return ok })
	if text, ok := use(first, "create_workspace", map[string]any{"handle": "claude", "name": "Claude"}); !ok {
		t.Fatal(text)
	}
	if text, ok := use(first, "attach_workspace", map[string]any{"handle": "claude"}); !ok {
		t.Fatal(text)
	}

	// ── Another chat, with a renewed token, goes on as the same agent ──
	tokens = exchange(t, iamURL, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {tokens.Refresh}})
	if text, ok := use(chat(tokens.Access), "whoami", nil); !ok || !strings.Contains(text, `"app":"Claude"`) || !strings.Contains(text, `"workspace":{`) {
		t.Fatalf("another chat: %s", text)
	}

	// ── The person sees it and disconnects it at once ──────────────────
	var list struct {
		Address string
		Items   []struct{ ID, Name string }
	}
	_, raw := ask("GET", "/api/v1/connected-apps", "", "")
	if err := json.Unmarshal([]byte(raw), &list); err != nil || list.Address != publicURL+"/mcp" || len(list.Items) != 1 || list.Items[0].Name != "Claude" {
		t.Fatalf("connected apps: %s", raw)
	}
	if res, raw := ask("DELETE", "/api/v1/connected-apps/"+list.Items[0].ID, "", ""); res.StatusCode != 204 {
		t.Fatalf("disconnect: %d %s", res.StatusCode, raw)
	}
	if res, _ := ask("POST", "/mcp", tokens.Access, `{}`); res.StatusCode != 401 {
		t.Fatalf("once disconnected: %d", res.StatusCode)
	}
	time.Sleep(6 * time.Second) // more than the clocks may differ
	tokens = exchange(t, iamURL, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {tokens.Refresh}})
	if res, _ := ask("POST", "/mcp", tokens.Access, `{}`); res.StatusCode != 401 {
		t.Fatalf("renewing the token is not signing in: %d", res.StatusCode)
	}
	former := tokens
	tokens, _ = signInFromClaude(t, iamURL, r.Apps.Permission)
	if text, ok := use(chat(tokens.Access), "whoami", nil); !ok || strings.Contains(text, `"workspace":{`) {
		t.Fatalf("signing in again connects it, in no workspace: %s", text)
	}

	old := exchange(t, iamURL, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {former.Refresh}})
	if res, _ := ask("POST", "/mcp", old.Access, `{}`); res.StatusCode != 401 {
		t.Fatalf("the sign-in from before came back to life: %d", res.StatusCode)
	}

	// ── Whoever comes in some other way may use apps once they sign in ─
	if err := env.UnassignRole(ctx, iamclient.RoleAssignment{OrganizationID: r.OrganizationID, UserID: r.OwnerUserID, RoleID: r.Apps.RoleID}); err != nil {
		t.Fatal(err)
	}
	login, _ = ask("GET", "/auth/login", "", "")
	back = newBrowser(t).hostedLogin(login.Header.Get("Location"), ownerEmail, ownerPassword)
	session = login.Cookies()
	ask("GET", "/auth/callback?"+back.RawQuery, "", "")
	eventually(t, "the role of apps to be back", func() bool { return strings.HasSuffix(setup(), ",2]") })

	// ── An app Ahoy does not know does not get in ──────────────────────
	b := newBrowser(t)
	refused := b.do("GET", askFor(iamURL, otherApp, otherReturn, ""), nil)
	if strings.Contains(refused.Location, "/hosted/login") {
		refused = b.signInAt(refused.Location, ownerEmail, ownerPassword)
	}
	if refused.Status != 403 || strings.Contains(refused.Location, "code=") {
		t.Fatalf("an unknown app: %d %s %s", refused.Status, refused.Location, refused.Body)
	}

	// ── A new address takes the place of the former one ────────────────
	moved := cfg
	moved.PublicURL = "http://localhost:5199"
	next, err := bootstrap.Provision(ctx, moved, pool, log)
	if err != nil || next.Apps.Audience != "http://localhost:5199/mcp" || next.Apps.ResourceID == r.Apps.ResourceID || next.Apps.RoleID == r.Apps.RoleID {
		t.Fatalf("after moving: %+v %v", next.Apps, err)
	}
	protected, err := env.ProtectedResources(ctx)
	if err != nil || len(protected) != 2 {
		t.Fatalf("%+v %v", protected, err)
	}
	for _, p := range protected {
		if p.Active != (p.ResourceID == next.Apps.ResourceID) {
			t.Errorf("%s active: %v", p.URI, p.Active)
		}
	}
	if home, err := bootstrap.Provision(ctx, cfg, pool, log); err != nil || home.Apps != r.Apps {
		t.Fatalf("moving back: %+v %v", home.Apps, err)
	}
}
