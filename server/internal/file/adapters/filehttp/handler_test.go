package filehttp_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/file/adapters/filehttp"
	"github.com/ahoy-network/ahoy/server/internal/file/adapters/filemem"
	"github.com/ahoy-network/ahoy/server/internal/file/filesvc"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/gofiber/fiber/v3"
)

func TestFilesOverHTTP(t *testing.T) {
	tenant := identity.NewTenantID()
	users := map[string]identity.UserID{"ann": identity.NewUserID(), "bob": identity.NewUserID()}
	svc := filesvc.New(filemem.New(), filemem.NewStorage(), txn.Inline{}, &eventtest.Recorder{})
	app := fiber.New(fiber.Config{Immutable: true, ErrorHandler: httpx.ErrorHandler(slog.New(slog.NewTextHandler(io.Discard, nil)))})
	r := app.Group("/api/v1", func(c fiber.Ctx) error {
		httpx.SetPrincipal(c, identity.Principal{User: users[c.Get("X-User")], Tenant: tenant})
		return c.Next()
	})
	filehttp.New(svc, svc).Register(r, func(p permission.Permission) fiber.Handler {
		return func(c fiber.Ctx) error {
			if p == permission.AdminAccess && c.Get("X-User") != "ann" {
				return errx.Forbidden("missing permission")
			}
			return c.Next()
		}
	})
	do := func(user, method, path, body string, want int) map[string]any {
		t.Helper()
		req := httptest.NewRequestWithContext(t.Context(), method, "/api/v1"+path, strings.NewReader(body))
		req.Header.Set("X-User", user)
		req.Header.Set("Content-Type", "application/json")
		res, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		raw, _ := io.ReadAll(res.Body)
		if res.StatusCode != want {
			t.Fatalf("%s %s as %s: %d %s", method, path, user, res.StatusCode, raw)
		}
		out := map[string]any{}
		_ = json.Unmarshal(raw, &out)
		return out
	}

	if p := do("bob", "GET", "/files/policy", "", 200); p["people"] != true || p["agents"] != "ask" || p["max_bytes"] != float64(25<<20) {
		t.Fatalf("policy: %v", p)
	}
	const strict = `{"people":true,"agents":"none","max_bytes":1048576,"space_bytes":10485760}`
	do("bob", "PUT", "/files/policy", strict, 403)
	do("bob", "GET", "/files/space", "", 403)
	do("ann", "PUT", "/files/policy", `{"agents":"none"}`, 400)
	if p := do("ann", "PUT", "/files/policy", strict, 200); p["agents"] != "none" {
		t.Fatalf("changed: %v", p)
	}

	up := do("bob", "POST", "/files", `{"name":"a.txt","size":6}`, 201)
	id := up["id"].(string)
	if up["ready"] != false || up["part_bytes"] == float64(0) {
		t.Fatalf("upload: %v", up)
	}
	content := "/files/" + id + "/content"
	do("bob", "PUT", content, "abc", 400)
	do("ann", "PUT", content+"?offset=0", "abc", 404)
	do("bob", "PUT", content+"?offset=0", "abc", 200)
	do("bob", "PUT", content+"?offset=5", "f", 409)
	if up := do("bob", "PUT", content+"?offset=3", "def", 200); up["ready"] != true {
		t.Fatalf("complete: %v", up)
	}
	if s := do("ann", "GET", "/files/space", "", 200); s["used_bytes"] != float64(6) {
		t.Fatalf("space: %v", s)
	}
	do("ann", "DELETE", "/files/"+id, "", 404)
	do("bob", "DELETE", "/files/"+id, "", 204)
	do("bob", "DELETE", "/files/"+id, "", 204)
	do("bob", "DELETE", "/files/nope", "", 404)
}
