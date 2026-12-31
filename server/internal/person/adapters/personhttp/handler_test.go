package personhttp_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/auth/adapters/authfake"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/person/adapters/personhttp"
	"github.com/ahoy-network/ahoy/server/internal/person/adapters/personmem"
	"github.com/ahoy-network/ahoy/server/internal/person/personsvc"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/gofiber/fiber/v3"
)

// circles answers with the same one to everybody.
type circles struct {
	room.Queries
	circle identity.Circle
}

func (c *circles) Circle(context.Context, identity.TenantID, identity.UserID) (identity.Circle, error) {
	return c.circle, nil
}

var (
	tenant = identity.NewTenantID()
	ann    = identity.NewUserID()
	bob    = identity.NewUserID()
)

// newApp serves the directory of ann and bob as the given user.
func newApp(t *testing.T, as identity.UserID, authz authfake.Authorizer) *fiber.App {
	t.Helper()
	svc := personsvc.New(personmem.New(), txn.Inline{}, &eventtest.Recorder{})
	for user, email := range map[identity.UserID]string{ann: "ann@acme.test", bob: "bob@acme.test"} {
		if err := svc.RecordSignIn(context.Background(), person.SignIn{Tenant: tenant, User: user, Email: email, At: time.Now()}); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Here(context.Background(), tenant, user); err != nil {
			t.Fatal(err)
		}
	}
	app := fiber.New(fiber.Config{ErrorHandler: httpx.ErrorHandler(slog.New(slog.NewTextHandler(io.Discard, nil)))})
	api := app.Group("/api/v1", func(c fiber.Ctx) error {
		httpx.SetPrincipal(c, identity.Principal{User: as, Tenant: tenant})
		return c.Next()
	})
	guard := func(p permission.Permission) fiber.Handler {
		return func(c fiber.Ctx) error {
			pr, err := httpx.PrincipalOf(c)
			if err != nil {
				return err
			}
			if err := authz.Authorize(c.Context(), pr, p); err != nil {
				return err
			}
			return c.Next()
		}
	}
	personhttp.New(svc, svc).Register(api, guard)
	personhttp.NewDirectory(svc, &circles{circle: identity.Circle{Everyone: true}}).Register(api, guard)
	return app
}

func do(t *testing.T, app *fiber.App, method, path, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	out := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func TestListNeedsRoomRead(t *testing.T) {
	status, body := do(t, newApp(t, ann, authfake.Allow(permission.RoomRead)), "GET", "/api/v1/people", "")
	items, _ := body["items"].([]any)
	if status != 200 || len(items) != 2 || items[0].(map[string]any)["handle"] != "ann" {
		t.Fatalf("list: %d %v", status, body)
	}
	if status, _ := do(t, newApp(t, ann, authfake.Allow()), "GET", "/api/v1/people", ""); status != 403 {
		t.Fatalf("without permission: %d", status)
	}
}

func TestMe(t *testing.T) {
	app := newApp(t, ann, authfake.Allow())
	if status, body := do(t, app, "GET", "/api/v1/people/me", ""); status != 200 || body["id"] != ann.String() || body["handle"] != "ann" {
		t.Fatalf("me: %d %v", status, body)
	}
	if status, body := do(t, app, "PATCH", "/api/v1/people/me", `{"handle":"anna"}`); status != 200 || body["handle"] != "anna" {
		t.Fatalf("rename: %d %v", status, body)
	}
	for body, want := range map[string]int{`{`: 400, `{"handle":"No!"}`: 400, `{"handle":"bob"}`: 409} {
		if status, out := do(t, app, "PATCH", "/api/v1/people/me", body); status != want {
			t.Errorf("%s: got %d %v, want %d", body, status, out, want)
		}
	}
	if status, _ := do(t, newApp(t, identity.NewUserID(), authfake.Allow()), "GET", "/api/v1/people/me", ""); status != 404 {
		t.Fatalf("not in the directory: %d", status)
	}
}

func TestProfile(t *testing.T) {
	app := newApp(t, ann, authfake.Allow())
	in := `{"name":"Ann B","title":"CFO","status":"Closing","location":"Lima","timezone":"America/Lima","about":"Numbers"}`
	status, body := do(t, app, "PUT", "/api/v1/people/me/profile", in)
	if status != 200 || body["name"] != "Ann B" || body["title"] != "CFO" || body["status"] != "Closing" || body["location"] != "Lima" ||
		body["timezone"] != "America/Lima" || body["about"] != "Numbers" || body["handle"] != "ann" {
		t.Fatalf("profile: %d %v", status, body)
	}
	if _, again := do(t, app, "GET", "/api/v1/people/me", ""); again["title"] != "CFO" {
		t.Fatalf("it is kept: %v", again)
	}
	for _, body := range []string{`{`, `{"name":""}`, `{"name":"Ann","timezone":"Nowhere"}`} {
		if status, out := do(t, app, "PUT", "/api/v1/people/me/profile", body); status != 400 {
			t.Errorf("%s: got %d %v", body, status, out)
		}
	}
}

func TestPresenceIsMutual(t *testing.T) {
	app := newApp(t, ann, authfake.Allow(permission.RoomRead))
	other := func() map[string]any {
		_, body := do(t, app, "GET", "/api/v1/people", "")
		return body["items"].([]any)[1].(map[string]any)
	}
	if bob := other(); bob["online"] != true || bob["seen_at"] == nil || bob["hides_presence"] != nil {
		t.Fatalf("bob is here: %v", bob)
	}
	if status, me := do(t, app, "PUT", "/api/v1/people/me/presence", `{"hidden":true}`); status != 200 || me["hides_presence"] != true {
		t.Fatalf("hide: %d %v", status, me)
	}
	if bob := other(); bob["online"] != false || bob["seen_at"] != nil {
		t.Fatalf("whoever hides does not see: %v", bob)
	}
	if status, _ := do(t, app, "PUT", "/api/v1/people/me/presence", `{}`); status != 400 {
		t.Fatalf("it has to say which: %d", status)
	}
}
