package sessionviewhttp_test

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/sessionview"
	"github.com/ahoy-network/ahoy/server/internal/sessionview/adapters/sessionviewhttp"
	"github.com/ahoy-network/ahoy/server/internal/sessionview/sessionviewsvc"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/gofiber/fiber/v3"
)

// one is a team with one agent.
type one struct {
	workspace.Queries
	w workspace.Workspace
}

func (o one) Get(_ context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID) (workspace.Workspace, error) {
	if tenant != o.w.Tenant || owner != o.w.Owner || id != o.w.ID {
		return workspace.Workspace{}, errx.NotFound("workspace not found")
	}
	return o.w, nil
}

func TestTheOwnerSeesTheSessionAsItGoes(t *testing.T) {
	w := workspace.Workspace{Tenant: identity.NewTenantID(), Owner: identity.NewUserID(), ID: identity.NewWorkspaceID(), ShowSession: true}
	svc := sessionviewsvc.New(one{w: w})
	app := fiber.New(fiber.Config{WriteTimeout: 200 * time.Millisecond, ErrorHandler: httpx.ErrorHandler(nil)})
	stranger := identity.NewUserID()
	var asked permission.Permission
	sessionviewhttp.New(svc, httpx.StreamOptions{Heartbeat: 50 * time.Millisecond}).Register(app.Group("/api/v1", func(c fiber.Ctx) error {
		user := w.Owner
		if c.Get("X-Test-User") == "stranger" {
			user = stranger
		}
		httpx.SetPrincipal(c, identity.Principal{User: user, Tenant: w.Tenant})
		return c.Next()
	}), func(p permission.Permission) fiber.Handler {
		asked = p
		return func(c fiber.Ctx) error { return c.Next() }
	})
	if asked != permission.WorkspaceRead {
		t.Fatalf("the route asks for %q", asked)
	}
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = app.Listener(ln, fiber.ListenConfig{DisableStartupMessage: true}) }()
	t.Cleanup(func() { svc.Stop(); _ = app.ShutdownWithTimeout(5 * time.Second) })
	get := func(as, path string) *http.Response {
		t.Helper()
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+ln.Addr().String()+"/api/v1/workspaces/"+path, nil)
		req.Header.Set("X-Test-User", as)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = res.Body.Close() })
		return res
	}
	for path, want := range map[string]int{"nope/session": 404, w.ID.String() + "/session?entries=x": 400, w.ID.String() + "/session?entries=0": 400} {
		if res := get("owner", path); res.StatusCode != want && (want != 400 || res.StatusCode != 422) {
			t.Errorf("%s: %d", path, res.StatusCode)
		}
	}
	if res := get("stranger", w.ID.String()+"/session"); res.StatusCode != http.StatusNotFound {
		t.Fatalf("someone else: %d", res.StatusCode)
	}

	at := svc.Attend(w.Tenant, w.ID)
	defer at.Close()
	res := get("owner", w.ID.String()+"/session?entries=3")
	if !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") || res.Header.Get("Cache-Control") != "no-cache" {
		t.Fatalf("headers: %v", res.Header)
	}
	lines := make(chan string, 1000)
	go func() {
		defer close(lines)
		for s := bufio.NewScanner(res.Body); s.Scan(); {
			lines <- s.Text()
		}
	}()
	until := func(want string) {
		t.Helper()
		timeout := time.After(5 * time.Second)
		for {
			select {
			case got, open := <-lines:
				if !open {
					t.Fatalf("it ended before %q", want)
				}
				if strings.Contains(got, want) {
					return
				}
			case <-timeout:
				t.Fatalf("timed out waiting for %q", want)
			}
		}
	}
	if got := at.Wanted(); got.Entries != 3 {
		t.Fatalf("wanted %+v", got)
	}
	time.Sleep(400 * time.Millisecond) // more than the write timeout
	if err := svc.Show(t.Context(), w.Tenant, w.Owner, w.ID, sessionview.Update{
		View: at.Wanted().View, Status: sessionview.StatusShown, Entries: []sessionview.Entry{{ID: "1", Kind: sessionview.KindSaid, Text: "hello"}},
	}); err != nil {
		t.Fatal(err)
	}
	until("event: session")
	until(`"text":"hello"`)
	until("event: alive")

	_ = res.Body.Close()
	for deadline := time.Now().Add(5 * time.Second); !at.Wanted().View.IsZero(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("still asked after the browser left")
		}
	}
}
