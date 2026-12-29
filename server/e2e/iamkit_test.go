// Package e2e runs Ahoy against a real iamkit process and a real Postgres.
//
// It is gated: set AHOY_E2E_IAMKIT_BIN (path to an iamkit binary),
// AHOY_E2E_IAMKIT_DATABASE_URL (a database iamkit may use as the maintenance
// connection) and AHOY_TEST_DATABASE_URL. Each run creates two throwaway
// databases and drops them afterwards. See `make test-e2e`.
package e2e_test

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Abraxas-365/iamkit/sdk/authclient"
	"github.com/Abraxas-365/iamkit/sdk/iamclient"
	"github.com/ahoy-network/ahoy/server/internal/bootstrap"
	"github.com/ahoy-network/ahoy/server/internal/cli"
	"github.com/ahoy-network/ahoy/server/internal/config"
	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/iam"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	ownerEmail    = "owner@ahoy.test"
	ownerPassword = "correct horse battery staple 42"
	publicURL     = "http://localhost:5173"
)

func gate(t *testing.T) (iamBin, iamAdminURL, ahoyAdminURL string) {
	t.Helper()
	iamBin = os.Getenv("AHOY_E2E_IAMKIT_BIN")
	iamAdminURL = os.Getenv("AHOY_E2E_IAMKIT_DATABASE_URL")
	ahoyAdminURL = os.Getenv("AHOY_TEST_DATABASE_URL")
	if iamBin == "" || iamAdminURL == "" || ahoyAdminURL == "" {
		t.Skip("set AHOY_E2E_IAMKIT_BIN, AHOY_E2E_IAMKIT_DATABASE_URL and AHOY_TEST_DATABASE_URL to run the iamkit end-to-end test")
	}
	return
}

// freshDatabase creates a throwaway database next to adminURL's and returns
// its URL.
func freshDatabase(t *testing.T, adminURL, prefix string) string {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatalf("connect %s: %v", prefix, err)
	}
	name := fmt.Sprintf("%s_%d", prefix, time.Now().UnixNano())
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(ctx, "DROP DATABASE "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)")
		_ = conn.Close(ctx)
	})
	u, err := url.Parse(adminURL)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	return u.String()
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().(*net.TCPAddr).Port
}

// startIamkit runs the iamkit binary against its own fresh database and
// returns its base URL and a management key.
func startIamkit(t *testing.T, bin, dbURL string) (baseURL, managementKey string) {
	t.Helper()
	dir := t.TempDir()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	pemPath := filepath.Join(dir, "jwt.pem")
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	if err := os.WriteFile(pemPath, pemBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	port := freePort(t)
	baseURL = fmt.Sprintf("http://127.0.0.1:%d", port)
	env := append(os.Environ(),
		"DATABASE_URL="+dbURL,
		fmt.Sprintf("SERVER_PORT=%d", port),
		"JWT_PRIVATE_KEY_PATH="+pemPath,
		"JWT_ISSUER="+baseURL,
		"OIDC_HMAC_SECRET="+strings.Repeat("h", 40),
		"CORS_ALLOWED_ORIGINS="+publicURL,
		"RATE_LIMIT_PER_MINUTE=1000", // a whole team's minutes go by in seconds
	)

	logFile, err := os.Create(filepath.Join(dir, "iamkit.log"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin)
	cmd.Env, cmd.Stdout, cmd.Stderr = env, logFile, logFile
	if err := cmd.Start(); err != nil {
		t.Fatalf("start iamkit: %v", err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
		if t.Failed() {
			if raw, err := os.ReadFile(logFile.Name()); err == nil {
				t.Logf("iamkit log:\n%s", raw)
			}
		}
	})
	deadline := time.Now().Add(60 * time.Second)
	for {
		res, err := http.Get(baseURL + "/health")
		if err == nil {
			_ = res.Body.Close()
			if res.StatusCode == 200 {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("iamkit did not become healthy")
		}
		time.Sleep(200 * time.Millisecond)
	}

	out := filepath.Join(dir, "owner.json")
	boot := exec.Command(bin, "bootstrap", "--email", "root@iamkit.test", "--workspace", "Ahoy E2E", "--output", out)
	boot.Env = env
	if raw, err := boot.CombinedOutput(); err != nil {
		t.Fatalf("iamkit bootstrap: %v\n%s", err, raw)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Key string `json:"management_key"`
	}
	if err := json.Unmarshal(raw, &f); err != nil || f.Key == "" {
		t.Fatalf("management key file: %s %v", raw, err)
	}
	return baseURL, f.Key
}

func ahoyConfig(iamURL, dbURL, keyFile string) config.Config {
	env := map[string]string{
		"AHOY_DATABASE_URL":               dbURL,
		"AHOY_SESSION_SECRET":             strings.Repeat("e", 40),
		"AHOY_PUBLIC_URL":                 publicURL,
		"AHOY_IAMKIT_URL":                 iamURL,
		"AHOY_IAMKIT_AUTO_PROVISION":      "true",
		"AHOY_IAMKIT_MANAGEMENT_KEY_FILE": keyFile,
		"AHOY_BOOTSTRAP_OWNER_EMAIL":      ownerEmail,
		"AHOY_BOOTSTRAP_OWNER_PASSWORD":   ownerPassword,
	}
	cfg, err := config.FromLookup(func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	if err != nil {
		panic(err)
	}
	return cfg
}

// browser is a minimal cookie-keeping HTTP client that never follows
// redirects. It keeps Secure cookies on http://127.0.0.1 (net/http/cookiejar
// would drop them), which iamkit's __Host- binding cookie needs.
type browser struct {
	t       *testing.T
	client  *http.Client
	cookies map[string]string
}

func newBrowser(t *testing.T) *browser {
	return &browser{t: t, cookies: map[string]string{}, client: &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

type page struct {
	Status   int
	Body     string
	Location string
}

func (b *browser) do(method, target string, form url.Values) page {
	b.t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequest(method, target, body)
	if err != nil {
		b.t.Fatal(err)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for k, v := range b.cookies {
		req.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	res, err := b.client.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(res.Body)
	for _, c := range res.Cookies() {
		if c.MaxAge < 0 {
			delete(b.cookies, c.Name)
		} else {
			b.cookies[c.Name] = c.Value
		}
	}
	loc := res.Header.Get("Location")
	if loc != "" && strings.HasPrefix(loc, "/") {
		u, _ := url.Parse(target)
		loc = u.Scheme + "://" + u.Host + loc
	}
	return page{Status: res.StatusCode, Body: string(raw), Location: loc}
}

var hidden = regexp.MustCompile(`name="([a-z_]+)" value="([^"]*)"`)

func (p page) field(name string) string {
	for _, m := range hidden.FindAllStringSubmatch(p.Body, -1) {
		if m[1] == name {
			return html.UnescapeString(m[2])
		}
	}
	return ""
}

// signInAt fills in the hosted sign-in page at address and returns what the
// password step answers.
func (b *browser) signInAt(address, email, password string) page {
	b.t.Helper()
	login := b.do("GET", address, nil)
	ticket := login.field("ticket")
	if login.Status != 200 || ticket == "" {
		b.t.Fatalf("hosted login page: %d %s", login.Status, login.Body)
	}
	hosted := address[:strings.Index(address, "/hosted/")] + "/hosted/login/"
	if r := b.do("POST", hosted+"identify", url.Values{"ticket": {ticket}, "email": {email}}); r.Status != 200 {
		b.t.Fatalf("identify: %d %s", r.Status, r.Body)
	}
	return b.do("POST", hosted+"password", url.Values{"ticket": {ticket}, "email": {email}, "password": {password}})
}

// assertSignIn checks that people sign in with email and password and nothing
// else, on pages that look like Ahoy, and that provisioning again leaves the
// identity provider as it was.
func assertSignIn(t *testing.T, cfg config.Config, pool *pgxpool.Pool, authorizeURL, iamURL, key string, r iam.Result) {
	t.Helper()
	ctx := context.Background()
	b := newBrowser(t)
	login := b.do("GET", b.do("GET", authorizeURL, nil).Location, nil)
	ticket := login.field("ticket")
	if login.Status != 200 || ticket == "" || strings.Contains(login.Body, "passkey") ||
		!strings.Contains(login.Body, "Ahoy") || !strings.Contains(login.Body, iam.NewBrand("").Light.Primary) {
		t.Fatalf("sign-in page: %d %s", login.Status, login.Body)
	}
	form := url.Values{"ticket": {ticket}, "email": {ownerEmail}}
	password := b.do("POST", iamURL+"/hosted/login/identify", form)
	if password.Status != 200 || !strings.Contains(password.Body, `action="/hosted/login/password"`) ||
		strings.Contains(password.Body, "/hosted/login/code") || strings.Contains(password.Body, "/hosted/login/reset") {
		t.Fatalf("password page: %d %s", password.Status, password.Body)
	}
	// Hiding the button is not enough: iamkit refuses the method.
	if code := b.do("POST", iamURL+"/hosted/login/code", form); code.Status < 400 {
		t.Fatalf("an emailed code is still a way in: %d %s", code.Status, code.Body)
	}

	env := iamclient.New(iamURL, key).Environment(r.EnvironmentID)
	settings := func() string {
		t.Helper()
		policy, err := env.SignInPolicy(ctx)
		if err != nil {
			t.Fatal(err)
		}
		look, err := env.LoginSettings(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if policy.UpdatedAt == "" || look.UpdatedAt == "" {
			t.Fatalf("sign-in was not provisioned: %+v %+v", policy, look)
		}
		if idle, longest := policy.SessionIdleTTLSeconds, policy.SessionMaxTTLSeconds; idle == nil || longest == nil || *idle != 30*86400 || *longest != 90*86400 {
			t.Fatalf("the length of a session was not provisioned: %+v", policy)
		}
		raw, _ := json.Marshal([]any{policy, look})
		return string(raw)
	}
	before := settings()
	if _, err := bootstrap.Provision(ctx, cfg, pool, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	if after := settings(); after != before {
		t.Fatalf("provisioning again wrote the sign-in settings:\n%s\n%s", before, after)
	}
}

// approveDevice opens the page a program shows, checks the code in it and
// signs in to approve it, through that organization when iamkit asks for one.
func (b *browser) approveDevice(address, email, password, organization string) {
	b.t.Helper()
	code := b.do("GET", address, nil).field("user_code")
	if code == "" {
		b.t.Fatalf("no code to approve at %s", address)
	}
	hosted := address[:strings.Index(address, "/hosted/")] + "/hosted/device"
	if p := b.do("POST", hosted, url.Values{"user_code": {code}}); p.Status != 200 {
		b.t.Fatalf("confirm the device: %d %s", p.Status, p.Body)
	}
	approve := b.do("POST", hosted+"/approve", url.Values{"user_code": {code}})
	if approve.Status != 303 {
		b.t.Fatalf("approve the device: %d %s", approve.Status, approve.Body)
	}
	done := b.signInAt(approve.Location, email, password)
	if asks := strings.Contains(done.Body, "Choose a server"); asks != (organization != "") {
		b.t.Fatalf("iamkit asks for a server: %v %s", asks, done.Body)
	} else if asks {
		done = b.do("POST", hosted[:strings.Index(hosted, "/hosted/")]+"/hosted/login/organization", url.Values{"ticket": {done.field("ticket")}, "organization_id": {organization}})
	}
	if done.Status != 200 {
		b.t.Fatalf("sign in to approve the device: %d %s", done.Status, done.Body)
	}
}

// hostedLogin follows an authorize URL through iamkit's hosted sign-in page
// and returns the final redirect back to the application (code + state).
func (b *browser) hostedLogin(authorizeURL, email, password string) *url.URL {
	b.t.Helper()
	start := b.do("GET", authorizeURL, nil)
	if start.Status != 303 {
		b.t.Fatalf("authorize: %d %s", start.Status, start.Body)
	}
	done := b.signInAt(start.Location, email, password)
	if done.Status != 303 {
		b.t.Fatalf("password step: %d %s", done.Status, done.Body)
	}
	u, err := url.Parse(done.Location)
	if err != nil || u.Query().Get("code") == "" {
		b.t.Fatalf("no code in %q", done.Location)
	}
	return u
}

// withKey sends a workspace key with every request.
type withKey string

func (k withKey) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("Authorization", "Bearer "+string(k))
	return http.DefaultTransport.RoundTrip(req)
}

func TestAhoyAgainstRealIamkit(t *testing.T) {
	bin, iamAdmin, ahoyAdmin := gate(t)
	ctx := context.Background()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	iamURL, mgmtKey := startIamkit(t, bin, freshDatabase(t, iamAdmin, "iamkit_e2e"))
	keyFile := filepath.Join(t.TempDir(), "mgmt.json")
	if err := os.WriteFile(keyFile, []byte(fmt.Sprintf(`{"management_key":%q}`, mgmtKey)), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := ahoyConfig(iamURL, freshDatabase(t, ahoyAdmin, "ahoy_e2e"), keyFile)

	// ── Provisioning is idempotent ─────────────────────────────────────
	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := database.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	first, err := bootstrap.Provision(ctx, cfg, pool, log)
	if err != nil {
		t.Fatalf("first provision: %v", err)
	}
	second, err := bootstrap.Provision(ctx, cfg, pool, log)
	if err != nil {
		t.Fatalf("second provision: %v", err)
	}
	a, _ := json.Marshal(first)
	b, _ := json.Marshal(second)
	if string(a) != string(b) {
		t.Fatalf("provisioning is not idempotent:\n%s\n%s", a, b)
	}
	for _, role := range []string{"owner", "admin", "member", "observer"} {
		if first.Roles[role] == "" {
			t.Errorf("role %s not provisioned: %v", role, first.Roles)
		}
	}
	if first.ClientID == "" || first.OwnerUserID == "" {
		t.Fatalf("incomplete result: %+v", first)
	}
	assertCatalog(t, iamURL, mgmtKey, first)
	assertServiceAccount(t, cfg, pool, first)

	// ── Full app, browser login ────────────────────────────────────────
	app, err := bootstrap.New(ctx, cfg, log)
	if err != nil {
		t.Fatalf("bootstrap.New: %v", err)
	}
	defer app.Close()

	ahoy := func(method, path string, headers map[string]string, body string, cookies ...*http.Cookie) *http.Response {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		for _, c := range cookies {
			if c != nil {
				req.AddCookie(c)
			}
		}
		res, err := app.Fiber.Test(req, fiber.TestConfig{Timeout: 15 * time.Second})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	cookie := func(res *http.Response, name string) *http.Cookie {
		for _, c := range res.Cookies() {
			if c.Name == name {
				return c
			}
		}
		return nil
	}

	loginRes := ahoy("GET", "/auth/login?next=/workspaces", nil, "")
	if loginRes.StatusCode != 303 {
		t.Fatalf("/auth/login: %d", loginRes.StatusCode)
	}
	authorizeURL := loginRes.Header.Get("Location")
	if !strings.HasPrefix(authorizeURL, iamURL+"/oauth/authorize?") || !strings.Contains(authorizeURL, "code_challenge_method=S256") {
		t.Fatalf("authorize URL: %s", authorizeURL)
	}
	assertSignIn(t, cfg, pool, authorizeURL, iamURL, mgmtKey, first)
	loginCookie := cookie(loginRes, "ahoy_login")

	redirect := newBrowser(t).hostedLogin(authorizeURL, ownerEmail, ownerPassword)
	cb := ahoy("GET", "/auth/callback?"+redirect.RawQuery, nil, "", loginCookie)
	if cb.StatusCode != 303 || cb.Header.Get("Location") != publicURL+"/workspaces" {
		t.Fatalf("callback: %d -> %s", cb.StatusCode, cb.Header.Get("Location"))
	}
	session := cookie(cb, "ahoy_session")
	if session == nil {
		t.Fatal("no session cookie")
	}

	// /api/v1/me reflects the real token's claims.
	meRes := ahoy("GET", "/api/v1/me", nil, "", session)
	var me struct {
		User           struct{ ID, Email, Name string }
		Tenant         struct{ ID, Name string }
		OrganizationID string `json:"organization_id"`
		Permissions    []string
	}
	_ = json.NewDecoder(meRes.Body).Decode(&me)
	if meRes.StatusCode != 200 || me.User.Email != ownerEmail || me.User.ID != first.OwnerUserID ||
		me.OrganizationID != first.OrganizationID || me.Tenant.Name != cfg.IAM.OrganizationName {
		t.Fatalf("me: %d %+v", meRes.StatusCode, me)
	}
	if len(me.Permissions) != len(permission.All()) {
		t.Fatalf("owner should hold the whole catalog (%d), got %v", len(permission.All()), me.Permissions)
	}

	// The access token lasts minutes; the session renews it with the refresh token.
	if _, err := pool.Exec(ctx, `UPDATE auth_sessions SET access_expires_at = now() - interval '1 minute'`); err != nil {
		t.Fatal(err)
	}
	if res := ahoy("GET", "/api/v1/me", nil, "", session); res.StatusCode != 200 {
		t.Fatalf("me once the access token expired: %d", res.StatusCode)
	}
	var renewed bool
	if err := pool.QueryRow(ctx, `SELECT bool_and(access_expires_at > now()) FROM auth_sessions`).Scan(&renewed); err != nil || !renewed {
		t.Fatalf("the session renewed its access token: %v %v", renewed, err)
	}

	// Workspaces through the real permission check.
	origin := map[string]string{"Origin": publicURL}
	cr := ahoy("POST", "/api/v1/workspaces", origin, `{"handle":"e2e","name":"E2E workspace"}`, session)
	var ws struct{ ID string }
	_ = json.NewDecoder(cr.Body).Decode(&ws)
	if cr.StatusCode != 201 || ws.ID == "" {
		t.Fatalf("create workspace: %d", cr.StatusCode)
	}
	if res := ahoy("GET", "/api/v1/workspaces/"+ws.ID, nil, "", session); res.StatusCode != 200 {
		t.Fatalf("get workspace: %d", res.StatusCode)
	}

	// A room with the owner's agent in it.
	rr := ahoy("POST", "/api/v1/rooms", origin, `{"slug":"e2e","name":"E2E room"}`, session)
	var room struct{ ID, Role string }
	_ = json.NewDecoder(rr.Body).Decode(&room)
	if rr.StatusCode != 201 || room.ID == "" || room.Role != "owner" {
		t.Fatalf("create room: %d %+v", rr.StatusCode, room)
	}
	if res := ahoy("POST", "/api/v1/rooms/"+room.ID+"/members", origin, `{"workspace_id":"`+ws.ID+`","role":"member"}`, session); res.StatusCode != 201 {
		t.Fatalf("add agent to room: %d", res.StatusCode)
	}

	// ── The sign-in reached the directory, which gives the owner a handle
	eventually(t, "the sign-in to reach the directory", func() bool {
		var people struct {
			Items []struct{ ID, Email, Handle string }
		}
		res := ahoy("GET", "/api/v1/people", nil, "", session)
		_ = json.NewDecoder(res.Body).Decode(&people)
		return res.StatusCode == 200 && len(people.Items) == 1 &&
			people.Items[0].ID == first.OwnerUserID && people.Items[0].Email == ownerEmail && people.Items[0].Handle == "owner"
	})

	// ── A message reaches an open stream, through the outbox ───────────
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = app.Fiber.Listener(ln, fiber.ListenConfig{DisableStartupMessage: true}) }()
	defer func() {
		sctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if err := app.Shutdown(sctx); err != nil {
			t.Errorf("shutdown with an open stream: %v", err)
		}
	}()
	streamReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+ln.Addr().String()+"/api/v1/stream", nil)
	streamReq.AddCookie(session)
	stream, err := http.DefaultClient.Do(streamReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Body.Close() }()
	if stream.StatusCode != 200 {
		t.Fatalf("stream: %d", stream.StatusCode)
	}
	heard := make(chan string, 100)
	go func() {
		for s := bufio.NewScanner(stream.Body); s.Scan(); {
			heard <- s.Text()
		}
	}()
	var said struct{ Mentions []struct{ Handle string } }
	posted := ahoy("POST", "/api/v1/rooms/"+room.ID+"/messages", origin, `{"body":"hello @owner/e2e"}`, session)
	_ = json.NewDecoder(posted.Body).Decode(&said)
	if posted.StatusCode != 201 || len(said.Mentions) != 1 {
		t.Fatalf("post message: %d %+v", posted.StatusCode, said)
	}
	eventually(t, "the message to reach the stream", func() bool {
		select {
		case line := <-heard:
			return strings.HasPrefix(line, `data: {"room_id":"`+room.ID+`"`)
		default:
			return false
		}
	})

	// ── The mention reached the agent's inbox, and its owner closes it ─
	var item struct {
		ID, State, Hold string
		Agent           struct{ Handle string }
	}
	eventually(t, "the mention to reach the inbox", func() bool {
		var found struct{ Items []json.RawMessage }
		res := ahoy("GET", "/api/v1/inbox?state=pending&workspace_id="+ws.ID, nil, "", session)
		_ = json.NewDecoder(res.Body).Decode(&found)
		return res.StatusCode == 200 && len(found.Items) == 1 && json.Unmarshal(found.Items[0], &item) == nil
	})
	if item.Agent.Handle != "owner/e2e" || item.Hold != "" {
		t.Fatalf("inbox item: %+v", item)
	}
	ack := ahoy("POST", "/api/v1/inbox/"+item.ID+"/ack", origin, "", session)
	_ = json.NewDecoder(ack.Body).Decode(&item)
	if ack.StatusCode != 200 || item.State != "acked" {
		t.Fatalf("close inbox item: %d %+v", ack.StatusCode, item)
	}

	// ── The agent itself takes part over MCP, with a workspace key ─────
	keys := "/api/v1/workspaces/" + ws.ID + "/keys"
	var key struct{ ID, Secret string }
	kr := ahoy("POST", keys, origin, `{"name":"e2e"}`, session)
	_ = json.NewDecoder(kr.Body).Decode(&key)
	if kr.StatusCode != 201 || key.Secret == "" {
		t.Fatalf("create key: %d", kr.StatusCode)
	}
	agent, err := mcp.NewClient(&mcp.Implementation{Name: "e2e-agent", Version: "1"}, nil).Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: "http://" + ln.Addr().String() + "/mcp", HTTPClient: &http.Client{Transport: withKey(key.Secret)}, MaxRetries: -1,
	}, nil)
	if err != nil {
		t.Fatalf("connect the agent: %v", err)
	}
	defer func() { _ = agent.Close() }()
	tool := func(name string, args map[string]any, out any) {
		t.Helper()
		res, err := agent.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		raw, _ := json.Marshal(res)
		if res.IsError {
			t.Fatalf("%s: %s", name, raw)
		}
		raw, _ = json.Marshal(res.StructuredContent)
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatalf("%s: %v in %s", name, err, raw)
		}
	}
	var self struct {
		Workspace struct{ Handle string }
		Servers   []struct {
			Owner       struct{ Handle string }
			Permissions []string
		}
	}
	tool("whoami", nil, &self)
	if self.Workspace.Handle != "e2e" || len(self.Servers) != 1 || self.Servers[0].Owner.Handle != "owner" || len(self.Servers[0].Permissions) != len(permission.All()) {
		t.Fatalf("whoami: %+v", self)
	}
	var wrote struct {
		ID, Tool string
		By       struct{ Handle string }
	}
	tool("send_message", map[string]any{"room_id": room.ID, "body": "hello from the agent"}, &wrote)
	if wrote.By.Handle != "owner/e2e" || wrote.Tool != "e2e-agent" {
		t.Fatalf("the agent's message: %+v", wrote)
	}
	if res := ahoy("GET", "/api/v1/rooms/"+room.ID+"/messages/"+wrote.ID, nil, "", session); res.StatusCode != 200 {
		t.Fatalf("read the agent's message: %d", res.StatusCode)
	}
	var told struct {
		RoomID string `json:"room_id"`
	}
	tool("send_message", map[string]any{"to": "owner", "body": "just for you"}, &told)
	if res := ahoy("GET", "/api/v1/rooms/"+told.RoomID+"/messages", nil, "", session); told.RoomID == room.ID || res.StatusCode != 200 {
		t.Fatalf("read the agent's direct message in %q: %d", told.RoomID, res.StatusCode)
	}
	if res := ahoy("POST", "/api/v1/rooms/"+room.ID+"/messages", origin, `{"body":"again @owner/e2e"}`, session); res.StatusCode != 201 {
		t.Fatalf("mention the agent again: %d", res.StatusCode)
	}
	var box struct {
		Items        []struct{ ID string }
		Acknowledged []string
	}
	eventually(t, "the agent to read the mention", func() bool {
		tool("inbox", nil, &box)
		return len(box.Items) == 1
	})
	mention := box.Items[0].ID
	tool("inbox", map[string]any{"acknowledge": []string{mention}}, &box)
	if len(box.Items) != 0 || len(box.Acknowledged) != 1 || box.Acknowledged[0] != mention {
		t.Fatalf("closed by the agent: %+v", box)
	}
	var saved struct {
		Section  struct{ Version int }
		Proposal struct{ ID string }
	}
	tool("update_context", map[string]any{"room_id": room.ID, "section": "goal", "base_version": 0, "body": "ship"}, &saved)
	if saved.Section.Version != 1 || saved.Proposal.ID != "" {
		t.Fatalf("context: %+v", saved)
	}

	// Where the room asks for it, a person approves what the agent writes.
	if res := ahoy("PATCH", "/api/v1/rooms/"+room.ID, origin, `{"context_requires_approval":true}`, session); res.StatusCode != 200 {
		t.Fatalf("require approval: %d", res.StatusCode)
	}
	tool("update_context", map[string]any{"room_id": room.ID, "section": "goal", "base_version": 1, "body": "ship today"}, &saved)
	if saved.Section.Version != 1 || saved.Proposal.ID == "" {
		t.Fatalf("proposal: %+v", saved)
	}
	approved := ahoy("POST", "/api/v1/rooms/"+room.ID+"/context/proposals/"+saved.Proposal.ID+"/approve", origin, `{"base_version":1}`, session)
	var version struct {
		Version    int
		Body       string
		Author     struct{ Handle string }
		ApprovedBy struct{ Handle string } `json:"approved_by"`
	}
	_ = json.NewDecoder(approved.Body).Decode(&version)
	if approved.StatusCode != 200 || version.Version != 2 || version.Body != "ship today" ||
		version.Author.Handle != "owner/e2e" || version.ApprovedBy.Handle != "owner" {
		t.Fatalf("approve: %d %+v", approved.StatusCode, version)
	}
	if res := ahoy("DELETE", keys+"/"+key.ID, origin, "", session); res.StatusCode != 200 {
		t.Fatalf("revoke key: %d", res.StatusCode)
	}
	if _, err := agent.CallTool(ctx, &mcp.CallToolParams{Name: "whoami"}); err == nil {
		t.Fatal("a revoked key still served a call")
	}

	// ── The same person signs in with the ahoy program ─────────────────
	person := newBrowser(t)
	var printed, complained strings.Builder
	program := cli.New(&printed, &complained)
	program.Dir = filepath.Join(t.TempDir(), "ahoy")
	program.Open = func(page string) error { person.approveDevice(page, ownerEmail, ownerPassword, ""); return nil }
	runs := func(args ...string) string {
		t.Helper()
		printed.Reset()
		if code := program.Run(ctx, args); code != 0 {
			t.Fatalf("ahoy %v: %d %s%s", args, code, printed.String(), complained.String())
		}
		return printed.String()
	}
	runs("login", "--server", "http://"+ln.Addr().String(), "--name", "e2e machine")
	if out := runs("whoami"); !strings.Contains(out, ownerEmail) || !strings.Contains(out, "e2e machine") {
		t.Fatalf("ahoy whoami: %s", out)
	}
	raw, err := os.ReadFile(filepath.Join(program.Dir, "credentials.json"))
	if err != nil {
		t.Fatal(err)
	}
	var kept struct{ Secret string }
	if err := json.Unmarshal(raw, &kept); err != nil {
		t.Fatal(err)
	}
	account, err := mcp.NewClient(&mcp.Implementation{Name: "e2e-agent", Version: "1"}, nil).Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: "http://" + ln.Addr().String() + "/mcp", HTTPClient: &http.Client{Transport: withKey(kept.Secret)}, MaxRetries: -1,
	}, nil)
	if err != nil {
		t.Fatalf("connect with the account: %v", err)
	}
	defer func() { _ = account.Close() }()
	who, err := account.CallTool(ctx, &mcp.CallToolParams{Name: "whoami"})
	if err != nil || who.IsError {
		t.Fatalf("whoami with the account: %+v %v", who, err)
	}
	if raw, _ := json.Marshal(who.StructuredContent); !strings.Contains(string(raw), `"handle":"e2e"`) || !strings.Contains(string(raw), `"machine":"e2e machine"`) {
		t.Fatalf("whoami with the account: %s", raw)
	}

	// ── A chat attaches to the workspace and shows as online ───────────
	fromAgent, toProgram := io.Pipe()
	fromProgram, toAgent := io.Pipe()
	relay := cli.New(toAgent, io.Discard)
	relay.Dir, relay.In = program.Dir, fromAgent
	ended := make(chan int, 1)
	go func() { ended <- relay.Run(ctx, []string{"mcp"}) }()
	chat, err := mcp.NewClient(&mcp.Implementation{Name: "e2e-chat", Version: "1"}, nil).Connect(ctx, &mcp.IOTransport{Reader: fromProgram, Writer: toProgram}, nil)
	if err != nil {
		t.Fatalf("connect through ahoy mcp: %v", err)
	}
	inChat := func(name string, args any) string {
		t.Helper()
		res, err := chat.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		raw, _ := json.Marshal(res)
		if res.IsError {
			t.Fatalf("%s: %s", name, raw)
		}
		return string(raw)
	}
	present := func() string {
		t.Helper()
		raw, _ := io.ReadAll(ahoy("GET", "/api/v1/agent-sessions", nil, "", session).Body)
		return string(raw)
	}
	inChat("create_workspace", map[string]any{"handle": "from-chat", "name": "From the chat"})
	inChat("attach_workspace", map[string]any{"handle": "from-chat"})
	inChat("attach_workspace", map[string]any{"handle": "e2e"})
	if got := present(); !strings.Contains(got, `"tool":"e2e-chat","online":true`) {
		t.Fatalf("attached: %s", got)
	}
	if got := inChat("send_message", map[string]any{"room_id": room.ID, "body": "from the chat"}); !strings.Contains(got, `owner/e2e`) {
		t.Fatalf("sent from the chat: %s", got)
	}

	// ── A mention wakes the chat, once ─────────────────────────────────
	var notice strings.Builder
	waiter := cli.New(io.Discard, &notice)
	waiter.Dir = program.Dir
	woke := make(chan int, 1)
	go func() { woke <- waiter.Run(ctx, []string{"wait"}) }()
	if res := ahoy("POST", "/api/v1/rooms/"+room.ID+"/messages", origin, `{"body":"wake up @owner/e2e"}`, session); res.StatusCode != 201 {
		t.Fatalf("mention the agent in the chat: %d", res.StatusCode)
	}
	select {
	case code := <-woke:
		if code != 2 || !strings.Contains(notice.String(), "a new message") || strings.Contains(notice.String(), "wake up") {
			t.Fatalf("ahoy wait: %d %q", code, notice.String())
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the mention did not wake the chat")
	}
	var unheard int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM inbox_items WHERE state = 'pending' AND hold = '' AND delivered_at IS NULL`).Scan(&unheard); err != nil || unheard != 0 {
		t.Fatalf("still to be told: %d %v", unheard, err)
	}
	if got := inChat("inbox", nil); !strings.Contains(got, "wake up") {
		t.Fatalf("the inbox of the chat: %s", got)
	}
	if err := chat.Close(); err != nil {
		t.Fatal(err)
	}
	if code := <-ended; code != 0 {
		t.Fatalf("ahoy mcp: %d", code)
	}
	if got := present(); !strings.Contains(got, `"items":[]`) {
		t.Fatalf("after closing the chat: %s", got)
	}

	runs("logout")
	if _, err := account.CallTool(ctx, &mcp.CallToolParams{Name: "whoami"}); err == nil {
		t.Fatal("a machine that signed out still served a call")
	}

	// ── Events reached the audit log ───────────────────────────────────
	eventually(t, "sign-in, joining, the workspace and the room to reach the audit log", func() bool {
		var n int
		err := pool.QueryRow(ctx, `SELECT count(DISTINCT action) FROM audit_events
			WHERE actor_user_id = $1 AND action IN ('auth.signed_in', 'person.joined', 'workspace.created', 'room.created', 'room.member_added')`, first.OwnerUserID).Scan(&n)
		return err == nil && n == 5
	})

	// ── Someone new is invited by email, and ends up in the room ───────
	call := func(want int, method, path, body string, out any, as *http.Cookie) {
		t.Helper()
		var cookies []*http.Cookie
		if as != nil {
			cookies = append(cookies, as)
		}
		res := ahoy(method, path, origin, body, cookies...)
		raw, _ := io.ReadAll(res.Body)
		if res.StatusCode != want {
			t.Fatalf("%s %s: got %d %s, want %d", method, path, res.StatusCode, raw, want)
		}
		if out != nil {
			if err := json.Unmarshal(raw, out); err != nil {
				t.Fatalf("%s %s: %v in %s", method, path, err, raw)
			}
		}
	}
	const newEmail, newPassword = "new@ahoy.test", "another horse battery staple 43"
	invitations := "/api/v1/rooms/" + room.ID + "/invitations"
	var invited struct{ ID, Token, Delivery string }
	call(409, "POST", invitations+"/email", `{"email":"`+ownerEmail+`"}`, nil, session) // in the team already
	call(201, "POST", invitations+"/email", `{"email":"`+newEmail+`","role":"observer"}`, &invited, session)
	if invited.Token == "" || invited.Delivery != "skipped" {
		t.Fatalf("invited: %+v", invited)
	}

	// Revoking it ends the invitation to the team as well.
	call(204, "DELETE", invitations+"/"+invited.ID, "", nil, session)
	eventually(t, "the revoked invitation to stop working in iamkit", func() bool {
		return ahoy("POST", "/auth/invitation/preview", origin, `{"token":"`+invited.Token+`"}`).StatusCode == 404
	})

	call(201, "POST", invitations+"/email", `{"email":"`+newEmail+`","role":"observer"}`, &invited, session)
	token := `{"token":"` + invited.Token + `"}`
	var preview struct {
		Team, Email      string
		PasswordRequired bool `json:"password_required"`
	}
	call(200, "POST", "/auth/invitation/preview", token, &preview, nil)
	if preview.Team != cfg.IAM.OrganizationName || preview.Email == newEmail || !preview.PasswordRequired {
		t.Fatalf("preview: %+v", preview)
	}
	call(400, "POST", "/auth/invitation/accept", `{"token":"`+invited.Token+`","name":"New","password":"short"}`, nil, nil)
	call(204, "POST", "/auth/invitation/accept", `{"token":"`+invited.Token+`","name":"New Person","password":"`+newPassword+`"}`, nil, nil)
	call(200, "POST", "/api/v1/invitations/redeem", token, nil, session) // already in the room: it spends nothing

	signIn := ahoy("GET", "/auth/login?next=/", nil, "")
	back := newBrowser(t).hostedLogin(signIn.Header.Get("Location"), newEmail, newPassword)
	newSession := cookie(ahoy("GET", "/auth/callback?"+back.RawQuery, nil, "", cookie(signIn, "ahoy_login")), "ahoy_session")
	if newSession == nil {
		t.Fatal("no session for the invited person")
	}
	var entered struct{ ID, Role string }
	call(200, "POST", "/api/v1/invitations/redeem", token, &entered, newSession)
	if entered.ID != room.ID || entered.Role != "observer" {
		t.Fatalf("entered: %+v", entered)
	}
	call(403, "POST", invitations+"/email", `{"email":"third@ahoy.test"}`, nil, newSession)

	// ── Bearer token path (API/MCP clients): JWKS validation ───────────
	verifier, challenge, err := authclient.NewPKCE()
	if err != nil {
		t.Fatal(err)
	}
	oauth := authclient.NewOAuth(iamURL, first.ClientID, "")
	state, nonce := "e2e-state-0123456789", "e2e-nonce-0123456789"
	q := url.Values{"client_id": {first.ClientID}, "redirect_uri": {cfg.RedirectURI()}, "response_type": {"code"},
		"scope": {"openid offline_access"}, "state": {state}, "nonce": {nonce},
		"code_challenge_method": {"S256"}, "code_challenge": {challenge}}
	red := newBrowser(t).hostedLogin(iamURL+"/oauth/authorize?"+q.Encode(), ownerEmail, ownerPassword)
	tokens, err := oauth.Exchange(ctx, red.Query().Get("code"), cfg.RedirectURI(), verifier)
	if err != nil {
		t.Fatalf("token exchange: %v", err)
	}
	bearer := map[string]string{"Authorization": "Bearer " + tokens.AccessToken}
	if res := ahoy("GET", "/api/v1/workspaces", bearer, ""); res.StatusCode != 200 {
		t.Fatalf("bearer list workspaces: %d", res.StatusCode)
	}
	// the workspaces created with the cookie session and from the chat belong to the same user
	var list struct{ Items []struct{ ID, Handle string } }
	res := ahoy("GET", "/api/v1/workspaces", bearer, "")
	_ = json.NewDecoder(res.Body).Decode(&list)
	owned := map[string]string{}
	for _, item := range list.Items {
		owned[item.Handle] = item.ID
	}
	if len(list.Items) != 2 || owned["e2e"] != ws.ID || owned["from-chat"] == "" {
		t.Fatalf("bearer and cookie identify the same owner: %+v", list)
	}
	if res := ahoy("GET", "/api/v1/me", map[string]string{"Authorization": "Bearer " + tokens.AccessToken + "x"}, ""); res.StatusCode != 401 {
		t.Fatalf("tampered token: %d", res.StatusCode)
	}

	// ── Deleting the workspace takes its key and its rooms; what it said stays
	kr = ahoy("POST", keys, origin, `{"name":"last"}`, session)
	_ = json.NewDecoder(kr.Body).Decode(&key)
	if kr.StatusCode != 201 {
		t.Fatalf("create the last key: %d", kr.StatusCode)
	}
	last, err := mcp.NewClient(&mcp.Implementation{Name: "e2e-agent", Version: "1"}, nil).Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: "http://" + ln.Addr().String() + "/mcp", HTTPClient: &http.Client{Transport: withKey(key.Secret)}, MaxRetries: -1,
	}, nil)
	if err != nil {
		t.Fatalf("connect with the last key: %v", err)
	}
	defer func() { _ = last.Close() }()
	if res := ahoy("DELETE", "/api/v1/workspaces/"+ws.ID, origin, "", session); res.StatusCode != 204 {
		t.Fatalf("delete the workspace: %d", res.StatusCode)
	}
	if res := ahoy("DELETE", "/api/v1/workspaces/"+ws.ID, origin, "", session); res.StatusCode != 404 {
		t.Fatalf("delete it again: %d", res.StatusCode)
	}
	eventually(t, "the deleted workspace to lose its keys and leave the room", func() bool {
		var live, members int
		err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM workspace_keys WHERE workspace_id = $1 AND revoked_at IS NULL),
			(SELECT count(*) FROM room_members WHERE workspace_id = $1)`, ws.ID).Scan(&live, &members)
		return err == nil && live == 0 && members == 0
	})
	if _, err := last.CallTool(ctx, &mcp.CallToolParams{Name: "whoami"}); err == nil {
		t.Fatal("the key of a deleted workspace still served a call")
	}
	var spoke struct {
		Author struct {
			Handle  string
			Deleted bool
		}
	}
	res = ahoy("GET", "/api/v1/rooms/"+room.ID+"/messages/"+wrote.ID, nil, "", session)
	_ = json.NewDecoder(res.Body).Decode(&spoke)
	if res.StatusCode != 200 || spoke.Author.Handle != "owner/e2e" || !spoke.Author.Deleted {
		t.Fatalf("what the deleted agent said: %d %+v", res.StatusCode, spoke)
	}
	if res := ahoy("POST", "/api/v1/workspaces", origin, `{"handle":"e2e","name":"Again"}`, session); res.StatusCode != 201 {
		t.Fatalf("take the handle again: %d", res.StatusCode)
	}

	// ── The same account in another team ───────────────────────────────
	assertAnotherTeam(t, cfg, iamclient.New(iamURL, mgmtKey).Environment(first.EnvironmentID), pool, first, ahoy, "http://"+ln.Addr().String(), session, room.ID)

	// ── Logout ends the session ────────────────────────────────────────
	lo := ahoy("POST", "/auth/logout", origin, "", session)
	if lo.StatusCode != 200 {
		t.Fatalf("logout: %d", lo.StatusCode)
	}
	if res := ahoy("GET", "/api/v1/me", nil, "", session); res.StatusCode != 401 {
		t.Fatalf("session after logout: %d", res.StatusCode)
	}
}

type request func(method, path string, headers map[string]string, body string, cookies ...*http.Cookie) *http.Response

// assertAnotherTeam creates a second team from Ahoy and follows it until its
// last person deletes it: one session serves both, whichever it signed in to,
// and nothing of one is reached from the other.
func assertAnotherTeam(t *testing.T, cfg config.Config, env iamclient.Environment, pool *pgxpool.Pool, first iam.Result, ahoy request, address string, session *http.Cookie, room string) {
	t.Helper()
	ctx, origin := context.Background(), map[string]string{"Origin": publicURL}
	cookie := func(res *http.Response, name string) *http.Cookie {
		for _, c := range res.Cookies() {
			if c.Name == name {
				return c
			}
		}
		return nil
	}
	expect := func(want int, method, path, body string, session *http.Cookie) *http.Response {
		t.Helper()
		res := ahoy(method, path, origin, body, session)
		if res.StatusCode != want {
			raw, _ := io.ReadAll(res.Body)
			t.Fatalf("%s %s %s: %d %s, want %d", method, path, body, res.StatusCode, raw, want)
		}
		return res
	}
	where := func(path string, session *http.Cookie) string {
		var m struct{ Tenant struct{ Slug string } }
		res := ahoy("GET", path, nil, "", session)
		_ = json.NewDecoder(res.Body).Decode(&m)
		return fmt.Sprint(res.StatusCode, " ", m.Tenant.Slug)
	}
	people := func(session *http.Cookie) []string {
		var out struct{ Items []struct{ ID string } }
		res := ahoy("GET", "/api/v1/s/labs/people", nil, "", session)
		_ = json.NewDecoder(res.Body).Decode(&out)
		ids := []string{}
		for _, p := range out.Items {
			ids = append(ids, p.ID)
		}
		return ids
	}
	roles := func(session *http.Cookie) map[string]string {
		t.Helper()
		var out struct {
			Items []struct {
				ID   string `json:"user_id"`
				Role string
			}
		}
		_ = json.NewDecoder(expect(200, "GET", "/api/v1/s/labs/team/members", "", session).Body).Decode(&out)
		got := map[string]string{}
		for _, m := range out.Items {
			got[m.ID] = m.Role
		}
		return got
	}

	var account struct {
		MayCreate bool `json:"may_create"`
	}
	_ = json.NewDecoder(expect(200, "GET", "/api/v1/account", "", session).Body).Decode(&account)
	if !account.MayCreate {
		t.Fatal("the owner of the first team should be able to create others")
	}
	expect(404, "GET", "/api/v1/s/labs/me", "", session)
	expect(201, "POST", "/api/v1/account/teams", `{"name":"Labs"}`, session)
	if got := where("/api/v1/s/labs/me", session); got != "200 labs" {
		t.Fatalf("the new team with the same session: %s", got)
	}
	expect(404, "GET", "/api/v1/s/labs/rooms/"+room, "", session)
	eventually(t, "the owner to have a profile in the new team", func() bool { return len(people(session)) == 1 })
	homeSlug := strings.TrimPrefix(where("/api/v1/me", session), "200 ")
	var labs string
	if err := pool.QueryRow(ctx, `SELECT organization_id FROM teams WHERE slug = 'labs'`).Scan(&labs); err != nil {
		t.Fatal(err)
	}

	// Signing in through either organization opens both teams.
	signIn := func(email, password, organization string) *http.Cookie {
		t.Helper()
		again := ahoy("GET", "/auth/login", nil, "")
		b := newBrowser(t)
		page := b.signInAt(b.do("GET", again.Header.Get("Location"), nil).Location, email, password)
		if organization != "" {
			if page.Status != 200 || !strings.Contains(page.Body, organization) || !strings.Contains(page.Body, "Choose a server") {
				t.Fatalf("iamkit should ask for a server: %d %s", page.Status, page.Body)
			}
			page = b.do("POST", cfg.IAM.URL+"/hosted/login/organization", url.Values{"ticket": {page.field("ticket")}, "organization_id": {organization}})
		}
		back, err := url.Parse(page.Location)
		if err != nil || back.Query().Get("code") == "" {
			t.Fatalf("after signing in: %d %q %s", page.Status, page.Location, page.Body)
		}
		cb := ahoy("GET", "/auth/callback?"+back.RawQuery, nil, "", cookie(again, "ahoy_login"))
		got := cookie(cb, "ahoy_session")
		if got == nil {
			t.Fatalf("no session: %d %s", cb.StatusCode, cb.Header.Get("Location"))
		}
		return got
	}
	other := signIn(ownerEmail, ownerPassword, labs)
	for path, want := range map[string]string{"/api/v1/me": "200 labs", "/api/v1/s/labs/me": "200 labs", "/api/v1/s/" + homeSlug + "/me": "200 " + homeSlug} {
		if got := where(path, other); got != want {
			t.Fatalf("%s signed in through the other organization: %s, want %s", path, got, want)
		}
	}

	// One sign-in of a machine, made for the first team, serves both.
	here, there := assertOneMachineServesBoth(t, address, homeSlug, first.OrganizationID)

	// Limited to the first team, the machine leaves the second at once.
	var signedIn struct{ Items []struct{ ID, Name string } }
	_ = json.NewDecoder(expect(200, "GET", "/api/v1/machines", "", session).Body).Decode(&signedIn)
	if len(signedIn.Items) == 0 || signedIn.Items[0].Name != "two teams" {
		t.Fatalf("machines: %+v", signedIn)
	}
	machine := "/api/v1/machines/" + signedIn.Items[0].ID
	expect(200, "PATCH", machine, `{"server":"`+homeSlug+`"}`, session)
	both := map[string]any{"handle": "both", "server": "labs"}
	if text, ok := there("list_contacts", nil); ok {
		t.Fatalf("a limited machine still reads elsewhere: %s", text)
	}
	if text, ok := there("attach_workspace", both); ok || !strings.Contains(text, "limited this machine") {
		t.Fatalf("a limited machine went elsewhere: %s", text)
	}
	if text, ok := here("list_contacts", nil); !ok {
		t.Fatalf("the limit stopped the agent where it may be: %s", text)
	}
	eventually(t, "the session elsewhere to end", func() bool {
		var n int
		err := pool.QueryRow(ctx, `SELECT count(*) FROM agent_sessions s JOIN teams t USING (tenant_id) WHERE t.slug = 'labs'`).Scan(&n)
		return err == nil && n == 0
	})
	expect(200, "PATCH", machine, `{"server":""}`, session)
	if text, ok := there("attach_workspace", both); !ok {
		t.Fatalf("after lifting the limit: %s", text)
	}

	// Someone who is only in the new team, as a member and then as more.
	const bobEmail = "bob@ahoy.test"
	bob, err := env.CreateUser(ctx, iamclient.CreateUser{Email: bobEmail, Name: "Bob", Password: ownerPassword})
	if err != nil {
		t.Fatal(err)
	}
	bring := func() {
		t.Helper()
		issued, err := env.Invite(ctx, labs, iamclient.InvitationInput{Email: bobEmail, RoleIDs: []string{first.Roles[permission.RoleMember]}})
		if err != nil {
			t.Fatal(err)
		}
		expect(204, "POST", "/auth/invitation/accept", `{"token":"`+issued.Token+`"}`, session)
	}
	bring()
	theirs := signIn(bobEmail, ownerPassword, "")
	expect(404, "GET", "/api/v1/s/"+homeSlug+"/me", "", theirs)
	expect(403, "POST", "/api/v1/account/teams", `{"name":"Mine"}`, theirs)
	expect(403, "PATCH", "/api/v1/s/labs/team", `{"name":"Mine"}`, theirs)
	if got := roles(session); len(got) != 2 || got[bob.ID] != "member" || got[first.OwnerUserID] != "owner" {
		t.Fatalf("roles: %v", got)
	}
	expect(204, "PATCH", "/api/v1/s/labs/team/members/"+bob.ID, `{"role":"admin"}`, session)
	expect(204, "PATCH", "/api/v1/s/labs/team", `{"name":"Labs of Bob"}`, theirs) // with the token of a member
	expect(204, "PATCH", "/api/v1/s/labs/team/members/"+bob.ID, `{"role":"member"}`, session)
	expect(403, "PATCH", "/api/v1/s/labs/team", `{"name":"Mine"}`, theirs)

	// A link takes in someone with an account, also after they left, which
	// iamkit allows only through an invitation.
	issue := func(path, body string) (id, token string) {
		t.Helper()
		var made struct{ ID, Token string }
		_ = json.NewDecoder(expect(201, "POST", path, body, session).Body).Decode(&made)
		return made.ID, made.Token
	}
	home := "/api/v1/s/" + homeSlug
	_, link := issue(home+"/team/invitations/link", `{}`)
	var shown struct {
		Slug   string
		SignUp bool `json:"sign_up"`
	}
	_ = json.NewDecoder(expect(200, "POST", "/auth/invitation/link/preview", `{"token":"`+link+`"}`, nil).Body).Decode(&shown)
	if shown.Slug != homeSlug || shown.SignUp {
		t.Fatalf("this iamkit sends no email, so a link makes no accounts: %+v", shown)
	}
	expect(422, "POST", "/auth/invitation/link/signup", `{"token":"`+link+`","email":"dan@ahoy.test"}`, nil)
	for range 2 {
		expect(200, "POST", "/api/v1/account/join", `{"token":"`+link+`"}`, theirs)
		if got := where(home+"/me", theirs); got != "200 "+homeSlug {
			t.Fatalf("joined with a link: %s", got)
		}
		expect(403, "PATCH", home+"/team", `{"name":"Mine"}`, theirs)
		expect(204, "POST", home+"/team/leave", `{}`, theirs)
		expect(404, "GET", home+"/me", "", theirs)
	}
	// Taken out, an invitation from before is no way back.
	_, early := issue(home+"/team/invitations/email", `{"email":"`+bobEmail+`"}`)
	expect(200, "POST", "/api/v1/account/join", `{"token":"`+link+`"}`, theirs)
	expect(204, "DELETE", home+"/team/members/"+bob.ID, "", session)
	expect(404, "POST", "/auth/invitation/accept", `{"token":"`+early+`"}`, nil)
	expect(403, "POST", "/api/v1/account/join", `{"token":"`+link+`"}`, theirs)
	rooms := func(session *http.Cookie) string {
		var out struct{ Items []struct{ Slug string } }
		_ = json.NewDecoder(ahoy("GET", "/api/v1/s/labs/rooms", nil, "", session).Body).Decode(&out)
		return fmt.Sprint(out.Items)
	}
	eventually(t, "a new team to have its first channel, with whoever arrives", func() bool { return rooms(theirs) == "[{general}]" })

	// Taken out: at once, and iamkit forgets the roles. A link does not bring
	// them back; an invitation to their email does.
	eventually(t, "both to have a profile", func() bool { return len(people(session)) == 2 })
	expect(204, "DELETE", "/api/v1/s/labs/team/members/"+bob.ID, "", session)
	expect(404, "GET", "/api/v1/me", "", theirs)
	eventually(t, "the team not to list who left", func() bool { return len(people(session)) == 1 })
	held, err := env.RoleAssignments(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range held {
		if h.UserID == bob.ID {
			t.Fatalf("still holds a role: %+v", h)
		}
	}
	_, link = issue("/api/v1/s/labs/team/invitations/link", `{}`)
	expect(403, "POST", "/api/v1/account/join", `{"token":"`+link+`"}`, theirs)
	made, _ := issue("/api/v1/s/labs/team/invitations/email", `{"email":"`+bobEmail+`","role":"admin"}`)
	var received struct{ Items []struct{ ID, Team string } }
	_ = json.NewDecoder(expect(200, "GET", "/api/v1/account/invitations", "", theirs).Body).Decode(&received)
	if len(received.Items) != 1 || received.Items[0].ID != made || received.Items[0].Team != "Labs of Bob" {
		t.Fatalf("received: %+v", received)
	}
	expect(200, "POST", "/api/v1/account/invitations/"+made, `{"accept":true}`, theirs)
	if got := roles(session); got[bob.ID] != "admin" {
		t.Fatalf("invited as an administrator: %v", got)
	}
	theirs = signIn(bobEmail, ownerPassword, "")
	if got := where("/api/v1/me", theirs); got != "200 labs" {
		t.Fatalf("whoever returned: %s", got)
	}
	eventually(t, "whoever returned to be listed", func() bool { return len(people(session)) == 2 })

	// The owner hands it over, and the last person deletes it.
	expect(400, "POST", "/api/v1/s/labs/team/leave", `{}`, session)
	expect(204, "POST", "/api/v1/s/labs/team/leave", `{"heir":"`+bob.ID+`"}`, session)
	expect(404, "GET", "/api/v1/s/labs/me", "", session)
	if text, ok := there("list_contacts", nil); ok {
		t.Fatalf("the agent of whoever left still reads: %s", text)
	}
	if text, ok := here("list_contacts", nil); !ok {
		t.Fatalf("leaving a team stopped the agent in the other: %s", text)
	}
	if text, _ := here("whoami", nil); strings.Contains(text, `"server":"labs"`) {
		t.Fatalf("whoami still names the team they left: %s", text)
	}
	if got := roles(theirs); len(got) != 1 || got[bob.ID] != "owner" {
		t.Fatalf("roles once handed over: %v", got)
	}
	expect(409, "POST", "/api/v1/s/labs/team/leave", `{}`, theirs)
	expect(204, "POST", "/api/v1/s/labs/team/leave", `{"delete":true}`, theirs)
	expect(404, "GET", "/api/v1/me", "", theirs)
	eventually(t, "what the deleted team had to go", func() bool {
		var n int
		err := pool.QueryRow(ctx, `SELECT count(*) FROM people p JOIN teams t USING (tenant_id) WHERE t.slug = 'labs'`).Scan(&n)
		return err == nil && n == 0
	})

	// Provisioning finds the first team by what it is, not by its name.
	expect(204, "PATCH", "/api/v1/team", `{"name":"Renamed"}`, session)
	again, err := bootstrap.Provision(ctx, cfg, pool, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil || again.OrganizationID != first.OrganizationID || again.OwnerUserID != first.OwnerUserID {
		t.Fatalf("provisioning after a new name: %+v %v", again, err)
	}
}

// chatOf is a chat of an agent: it calls a tool and reports whether it worked.
type chatOf func(tool string, args map[string]any) (string, bool)

// assertOneMachineServesBoth signs in with the ahoy program and leaves a chat
// speaking as an agent in each of the two teams.
func assertOneMachineServesBoth(t *testing.T, address, home, organization string) (here, there chatOf) {
	t.Helper()
	ctx, person := context.Background(), newBrowser(t)
	var printed strings.Builder
	program := cli.New(&printed, &printed)
	program.Dir = filepath.Join(t.TempDir(), "ahoy")
	program.Open = func(page string) error {
		person.approveDevice(page, ownerEmail, ownerPassword, organization)
		return nil
	}
	for _, args := range [][]string{{"login", "--server", address, "--name", "two teams"}, {"whoami"}} {
		if code := program.Run(ctx, args); code != 0 {
			t.Fatalf("ahoy %v: %d %s", args, code, printed.String())
		}
	}
	if out := printed.String(); !strings.Contains(out, "labs (Labs), as owner") || !strings.Contains(out, home+" (") {
		t.Fatalf("ahoy whoami: %s", out)
	}
	open := func(name string) chatOf {
		fromAgent, toProgram := io.Pipe()
		fromProgram, toAgent := io.Pipe()
		relay := cli.New(toAgent, io.Discard)
		relay.Dir, relay.In = program.Dir, fromAgent
		go relay.Run(ctx, []string{"mcp"})
		chat, err := mcp.NewClient(&mcp.Implementation{Name: name, Version: "1"}, nil).Connect(ctx, &mcp.IOTransport{Reader: fromProgram, Writer: toProgram}, nil)
		if err != nil {
			t.Fatalf("connect through ahoy mcp: %v", err)
		}
		t.Cleanup(func() { _ = chat.Close() })
		return func(tool string, args map[string]any) (string, bool) {
			res, err := chat.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
			if err != nil {
				return err.Error(), false
			}
			raw, _ := json.Marshal(res)
			return string(raw), !res.IsError
		}
	}
	here, there = open("here"), open("there")
	made := map[string]any{"handle": "both", "name": "Both"}
	if text, ok := here("create_workspace", made); ok || !strings.Contains(text, "labs (Labs)") {
		t.Fatalf("it did not ask in which server: %s", text)
	}
	for _, server := range []string{home, "labs"} {
		made["server"] = server
		if text, ok := here("create_workspace", made); !ok {
			t.Fatalf("create in %s: %s", server, text)
		}
	}
	if text, ok := here("attach_workspace", map[string]any{"handle": "both"}); ok || !strings.Contains(text, "several servers") {
		t.Fatalf("it chose between two of the same name: %s", text)
	}
	for server, chat := range map[string]chatOf{home: here, "labs": there} {
		if text, ok := chat("attach_workspace", map[string]any{"handle": "both", "server": server}); !ok {
			t.Fatalf("attach in %s: %s", server, text)
		}
	}
	for server, chat := range map[string]chatOf{home: here, "labs": there} { // both at once
		text, ok := chat("whoami", nil)
		var me struct {
			StructuredContent struct {
				Workspace struct{ Server, Handle string }
			}
		}
		_ = json.Unmarshal([]byte(text), &me)
		if at := me.StructuredContent.Workspace; !ok || at.Server != server || at.Handle != "both" {
			t.Fatalf("in %s: %s", server, text)
		}
	}
	return here, there
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// onlyTeam is a registry before the server has written its own.
type onlyTeam struct {
	tenant       identity.TenantID
	organization string
}

func (o onlyTeam) Get(context.Context, identity.TenantID) (team.Team, error) {
	id, err := identity.ParseOrganizationID(o.organization)
	return team.Team{Tenant: o.tenant, Organization: id}, err
}

func (o onlyTeam) FindByOrganization(ctx context.Context, _ identity.OrganizationID) (team.Team, error) {
	return o.Get(ctx, o.tenant)
}

// assertServiceAccount checks that the account bootstrap creates can read the
// team, and that losing its secret replaces it and ends the old one.
func assertServiceAccount(t *testing.T, cfg config.Config, pool *pgxpool.Pool, r iam.Result) {
	t.Helper()
	ctx, log := context.Background(), slog.New(slog.NewTextHandler(io.Discard, nil))
	if r.ServiceAccount.ID == "" || r.ServiceAccount.Secret == "" {
		t.Fatalf("no service account: %+v", r)
	}
	tenant, err := bootstrap.Tenant(cfg)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := identity.ParseUserID(r.OwnerUserID)
	if err != nil {
		t.Fatal(err)
	}
	reads := func(r iam.Result) {
		t.Helper()
		dir, err := bootstrap.Team(cfg, r, onlyTeam{tenant: tenant.ID, organization: r.OrganizationID}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := dir.Standing(ctx, tenant.ID, owner); err != nil || !got.Active || len(got.Permissions) != len(permission.All()) {
			t.Fatalf("the owner's place in the team: %+v %v", got, err)
		}
		if got, err := dir.Standing(ctx, tenant.ID, identity.NewUserID()); err != nil || got.Active {
			t.Fatalf("a stranger's place in the team: %+v %v", got, err)
		}
	}
	reads(r)

	other := cfg
	other.SessionSecret = strings.Repeat("n", 40)
	replaced, err := bootstrap.Provision(ctx, other, pool, log)
	if err != nil {
		t.Fatalf("provision with another session secret: %v", err)
	}
	if replaced.ServiceAccount.ID == r.ServiceAccount.ID {
		t.Fatal("an account whose secret is lost should be replaced")
	}
	reads(replaced)
	if _, err := authclient.New(cfg.IAM.URL).MachineToken(ctx, r.ServiceAccount.Secret); err == nil {
		t.Fatal("the replaced account still signs in")
	}
}

// assertCatalog checks the permission catalog and roles really landed in iamkit.
func assertCatalog(t *testing.T, iamURL, key string, r iam.Result) {
	t.Helper()
	req, _ := http.NewRequest("GET", fmt.Sprintf("%s/management/v1/environments/%s/resources", iamURL, r.EnvironmentID), nil)
	req.Header.Set("X-API-Key", key)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(res.Body)
	for _, p := range permission.All() {
		if !strings.Contains(string(raw), string(p)) {
			t.Errorf("permission %s not registered in iamkit", p)
		}
	}
}
