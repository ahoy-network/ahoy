package server_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/auth/adapters/authfake"
	"github.com/ahoy-network/ahoy/server/internal/auth/adapters/authhttp"
	"github.com/ahoy-network/ahoy/server/internal/auth/authmodule"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/platform"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
	"github.com/ahoy-network/ahoy/server/internal/server"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/gofiber/fiber/v3"
)

type pinger struct{ err error }

func (p pinger) Ping(context.Context) error { return p.err }

func authOf(t *testing.T) *authhttp.Handler {
	t.Helper()
	idp := authfake.NewProvider()
	box, _ := secretbox.New(strings.Repeat("s", 32))
	return authmodule.New(authmodule.Deps{
		Repository: authfake.NewRepository(), Tx: txn.Inline{}, Events: &eventtest.Recorder{}, Provider: idp, Verifier: authfake.Verifier{P: idp}, Authorizer: authfake.Allow(),
		Tenants: platformoss.SingleTenant{Tenant: platform.Tenant{ID: identity.NewTenantID()}}, Box: box, Log: slog.New(slog.DiscardHandler), SessionTTL: time.Hour,
		HTTP: authhttp.Options{PublicURL: "http://localhost:5173", AllowedOrigins: []string{"http://localhost:5173"}},
	}).HTTP
}

func build(t *testing.T, db server.Pinger) *fiber.App {
	t.Helper()
	return server.New(server.Deps{Log: slog.New(slog.DiscardHandler), Auth: authOf(t), DB: db, AllowedOrigins: []string{"http://localhost:5173"}, Version: "test"})
}

// Fiber strings alias buffers that fasthttp reuses; a stored handle or slug
// would silently turn into another request's bytes.
func TestRequestStringsAreImmutable(t *testing.T) {
	if !build(t, pinger{}).Config().Immutable {
		t.Fatal("server.New must set fiber.Config.Immutable")
	}
}

func newApp(t *testing.T, db server.Pinger) http.Handler {
	t.Helper()
	app := build(t, db)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		res, err := app.Test(r)
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range res.Header {
			w.Header()[k] = v
		}
		w.WriteHeader(res.StatusCode)
		_, _ = io.Copy(w, res.Body)
	})
}

func get(t *testing.T, h http.Handler, method, path string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHealthz(t *testing.T) {
	rec := get(t, newApp(t, pinger{}), "GET", "/healthz", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"status":"ok"`) || !strings.Contains(rec.Body.String(), `"version":"test"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

func TestHealthzDoesNotNeedDatabase(t *testing.T) {
	if rec := get(t, newApp(t, pinger{err: errors.New("down")}), "GET", "/healthz", nil); rec.Code != 200 {
		t.Fatalf("liveness must not depend on the database: %d", rec.Code)
	}
}

func TestReadyz(t *testing.T) {
	if rec := get(t, newApp(t, pinger{}), "GET", "/readyz", nil); rec.Code != 200 {
		t.Fatalf("ready: %d %s", rec.Code, rec.Body)
	}
	rec := get(t, newApp(t, pinger{err: errors.New("connection refused to 10.0.0.5")}), "GET", "/readyz", nil)
	if rec.Code != 502 || strings.Contains(rec.Body.String(), "10.0.0.5") {
		t.Fatalf("db down must be reported without leaking details: %d %s", rec.Code, rec.Body)
	}
}

func TestRequestIDIsGeneratedAndEchoed(t *testing.T) {
	h := newApp(t, pinger{})
	if id := get(t, h, "GET", "/healthz", nil).Header().Get("X-Request-ID"); id == "" {
		t.Fatal("a request id must be generated")
	}
	if id := get(t, h, "GET", "/healthz", map[string]string{"X-Request-ID": "abc-123"}).Header().Get("X-Request-ID"); id != "abc-123" {
		t.Fatalf("incoming request id should be kept, got %q", id)
	}
	rec := get(t, h, "GET", "/api/v1/me", nil)
	if rec.Code != 401 || !strings.Contains(rec.Body.String(), `"request_id"`) {
		t.Fatalf("error bodies carry the request id: %d %s", rec.Code, rec.Body)
	}
}

func TestCORSForViteDevServer(t *testing.T) {
	h := newApp(t, pinger{})
	rec := get(t, h, "OPTIONS", "/api/v1/me", map[string]string{
		"Origin": "http://localhost:5173", "Access-Control-Request-Method": "POST", "Access-Control-Request-Headers": "content-type",
	})
	if rec.Code != 204 || rec.Header().Get("Access-Control-Allow-Origin") != "http://localhost:5173" ||
		rec.Header().Get("Access-Control-Allow-Credentials") != "true" {
		t.Fatalf("preflight: %d %v", rec.Code, rec.Header())
	}
	rec = get(t, h, "GET", "/healthz", map[string]string{"Origin": "https://evil.test"})
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("foreign origins must not be allowed: %v", rec.Header())
	}
}

func TestUnknownRouteIsJSON404(t *testing.T) {
	rec := get(t, newApp(t, pinger{}), "GET", "/nope", nil)
	if rec.Code != 404 || !strings.Contains(rec.Body.String(), `"NOT_FOUND"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

func TestPanicIsRecovered(t *testing.T) {
	// The recover middleware is part of the stack: a panicking dependency must
	// yield a 500, not a dropped connection.
	h := newApp(t, panicker{})
	if rec := get(t, h, "GET", "/readyz", nil); rec.Code != 500 {
		t.Fatalf("panic: %d %s", rec.Code, rec.Body)
	}
}

type panicker struct{}

func (panicker) Ping(context.Context) error { panic("boom") }

func TestTheGuideOfAnAgentNamesThisServer(t *testing.T) {
	app := server.New(server.Deps{Log: slog.New(slog.DiscardHandler), Auth: authOf(t), DB: pinger{}, AllowedOrigins: []string{"http://localhost:5173"}, PublicURL: "https://ahoy.test"})
	res, err := app.Test(httptest.NewRequest(http.MethodGet, "/connect.md", nil))
	if err != nil {
		t.Fatal(err)
	}
	guide, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/plain") {
		t.Fatalf("%d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	if strings.Contains(string(guide), "@SERVER@") || !strings.Contains(string(guide), "curl -fsSL https://ahoy.test/install.sh | sh -s -- --yes\n") ||
		!strings.Contains(string(guide), "(irm https://ahoy.test/install.ps1)") ||
		!strings.Contains(string(guide), "`https://ahoy.test/mcp`") {
		t.Fatalf("the guide does not name this server: %s", guide)
	}
}

// The address where another system posts is its credential.
func TestTheSecretOfAHookIsNotLogged(t *testing.T) {
	var log bytes.Buffer
	taken := ""
	app := server.New(server.Deps{
		Log: slog.New(slog.NewTextHandler(&log, nil)), Auth: authOf(t), DB: pinger{}, AllowedOrigins: []string{"http://localhost:5173"},
		Hooks: func(c fiber.Ctx) error { taken = c.Params("secret"); return errors.New("broken") },
	})
	for _, path := range []string{"/HOOKS/ahn_secret", "//hooks/ahn_secret", "/hooks/ahn_secret/more"} {
		if _, err := app.Test(httptest.NewRequest(http.MethodPost, path, strings.NewReader("hi"))); err != nil {
			t.Fatal(err)
		}
	}
	if taken != "ahn_secret" || log.Len() == 0 || strings.Contains(log.String(), "ahn_secret") {
		t.Fatalf("taken %q, logged %s", taken, log.String())
	}
}

func TestTheInstallScriptSignsInToThisServer(t *testing.T) {
	app := server.New(server.Deps{Log: slog.New(slog.DiscardHandler), Auth: authOf(t), DB: pinger{}, AllowedOrigins: []string{"http://localhost:5173"}, PublicURL: "https://ahoy.test/it's $(here)"})
	res, err := app.Test(httptest.NewRequest(http.MethodGet, "/install.sh", nil))
	if err != nil {
		t.Fatal(err)
	}
	script, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/plain") {
		t.Fatalf("%d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	if !strings.HasPrefix(string(script), "#!/bin/sh\n") || strings.Contains(string(script), "@SERVER@") ||
		!strings.Contains(string(script), `server='https://ahoy.test/it'\''s $(here)'`+"\n") {
		t.Fatalf("the script does not name this server: %s", script)
	}
}
