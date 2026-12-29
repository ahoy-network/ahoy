package connectedapphttp_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/connectedapp"
	"github.com/ahoy-network/ahoy/server/internal/connectedapp/adapters/connectedapphttp"
	"github.com/ahoy-network/ahoy/server/internal/connectedapp/adapters/connectedappmem"
	"github.com/ahoy-network/ahoy/server/internal/connectedapp/connectedappsvc"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/gofiber/fiber/v3"
)

func TestAPersonSeesAndDisconnectsTheirOwnApps(t *testing.T) {
	tenant, ann, bob := identity.NewTenantID(), identity.NewUserID(), identity.NewUserID()
	repo, at := connectedappmem.New(), time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	app := connectedapp.App{ID: identity.NewConnectedAppID(), Tenant: tenant, User: ann, Client: "c", Name: "Claude", ConnectedAt: at, LastUsedAt: at}
	if _, err := repo.Create(context.Background(), app); err != nil {
		t.Fatal(err)
	}
	svc := connectedappsvc.New(connectedappsvc.Deps{Repository: repo, Tx: txn.Inline{}, Events: &eventtest.Recorder{}})
	web := fiber.New(fiber.Config{ErrorHandler: httpx.ErrorHandler(slog.New(slog.NewTextHandler(io.Discard, nil)))})
	connectedapphttp.New(svc, svc, "https://ahoy.test/mcp").Register(web.Group("/api/v1", func(c fiber.Ctx) error {
		who := ann
		if c.Get("X-Test-User") == "bob" {
			who = bob
		}
		httpx.SetPrincipal(c, identity.Principal{User: who, Tenant: tenant})
		return c.Next()
	}), nil)
	do := func(want int, method, path, as string) connectedapphttp.List {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1/connected-apps"+path, nil)
		req.Header.Set("X-Test-User", as)
		res, err := web.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		if res.StatusCode != want {
			t.Fatalf("%s %s as %s: %d, want %d", method, path, as, res.StatusCode, want)
		}
		var out connectedapphttp.List
		if want == 200 {
			if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
				t.Fatal(err)
			}
		}
		return out
	}
	if got := do(200, "GET", "", "ann"); got.Address != "https://ahoy.test/mcp" || len(got.Items) != 1 || got.Items[0].Name != "Claude" {
		t.Fatalf("%+v", got)
	}
	if got := do(200, "GET", "", "bob"); got.Items == nil || len(got.Items) != 0 {
		t.Fatalf("bob sees %+v", got)
	}
	do(404, "DELETE", "/"+app.ID.String(), "bob")
	do(404, "DELETE", "/nonsense", "ann")
	do(204, "DELETE", "/"+app.ID.String(), "ann")
	do(204, "DELETE", "/"+app.ID.String(), "ann")
	if got := do(200, "GET", "", "ann"); len(got.Items) != 0 {
		t.Fatalf("still there: %+v", got)
	}
}
