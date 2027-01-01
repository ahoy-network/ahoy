package picturehttp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/auth/adapters/authfake"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/picture"
	"github.com/ahoy-network/ahoy/server/internal/picture/adapters/picturehttp"
	"github.com/ahoy-network/ahoy/server/internal/picture/adapters/picturemem"
	"github.com/ahoy-network/ahoy/server/internal/picture/picturesvc"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacemem"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacesvc"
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

type world struct {
	t            *testing.T
	tenant       identity.TenantID
	ann, bob     identity.UserID
	seen, hidden workspace.Workspace // of ann
	svc          *picturesvc.Service
	workspaces   *workspacemem.Repository
	rec          *eventtest.Recorder
	as           identity.UserID
	authz        authfake.Authorizer
	app          *fiber.App
	circles      *circles
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{
		t: t, tenant: identity.NewTenantID(), ann: identity.NewUserID(), bob: identity.NewUserID(),
		workspaces: workspacemem.New(), rec: &eventtest.Recorder{}, circles: &circles{circle: identity.Circle{Everyone: true}}, authz: authfake.Allow(permission.All()...),
	}
	w.as = w.ann
	add := func(handle string, v workspace.Visibility) workspace.Workspace {
		x := workspace.Workspace{
			ID: identity.NewWorkspaceID(), Tenant: w.tenant, Owner: w.ann, Handle: handle, Name: handle, Visibility: v, WakePolicy: workspace.WakeAnyone,
		}
		if err := w.workspaces.Create(t.Context(), x); err != nil {
			t.Fatal(err)
		}
		return x
	}
	w.seen, w.hidden = add("seen", workspace.VisibilityTeam), add("hidden", workspace.VisibilityPrivate)
	w.svc = picturesvc.New(picturemem.New(), workspacesvc.New(w.workspaces, platformoss.UnlimitedPlans{}, txn.Inline{}, &eventtest.Recorder{}), w.circles, txn.Inline{}, w.rec)
	w.app = fiber.New(fiber.Config{Immutable: true, ErrorHandler: httpx.ErrorHandler(slog.New(slog.NewTextHandler(io.Discard, nil)))})
	api := w.app.Group("/api/v1", func(c fiber.Ctx) error {
		httpx.SetPrincipal(c, identity.Principal{User: w.as, Tenant: w.tenant})
		return c.Next()
	})
	picturehttp.New(w.svc, w.svc).Register(api, func(p permission.Permission) fiber.Handler {
		return func(c fiber.Ctx) error {
			pr, err := httpx.PrincipalOf(c)
			if err != nil {
				return err
			}
			if err := w.authz.Authorize(c.Context(), pr, p); err != nil {
				return err
			}
			return c.Next()
		}
	})
	return w
}

func (w *world) do(method, path string, body []byte) (*http.Response, []byte) {
	w.t.Helper()
	req := httptest.NewRequest(method, "/api/v1"+path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "text/html") // what the client says it is does not count
	res, err := w.app.Test(req)
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	out, err := io.ReadAll(res.Body)
	if err != nil {
		w.t.Fatal(err)
	}
	return res, out
}

func (w *world) want(status int, method, path string, body []byte) []byte {
	w.t.Helper()
	res, out := w.do(method, path, body)
	if res.StatusCode != status {
		w.t.Fatalf("%s %s: got %d %s, want %d", method, path, res.StatusCode, out, status)
	}
	return out
}

func (w *world) kinds() []string {
	w.t.Helper()
	var got struct{ Items []picturehttp.Info }
	if err := json.Unmarshal(w.want(200, "GET", "/pictures", nil), &got); err != nil {
		w.t.Fatal(err)
	}
	out := []string{}
	for _, i := range got.Items {
		out = append(out, i.Kind+" "+i.ID)
	}
	return out
}

func dot(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestOneSetsTheirOwnAndTheirAgents(t *testing.T) {
	w := newWorld(t)
	file := dot(t)
	var info picturehttp.Info
	if err := json.Unmarshal(w.want(200, "PUT", "/people/me/picture", file), &info); err != nil || info.Kind != "person" || info.ID != w.ann.String() {
		t.Fatalf("mine: %+v %v", info, err)
	}
	w.want(200, "PUT", "/workspaces/"+w.seen.ID.String()+"/picture", file)
	w.want(200, "PUT", "/workspaces/"+w.hidden.ID.String()+"/picture", file)
	w.want(200, "PUT", "/team/picture", file)
	w.want(400, "PUT", "/people/me/picture", []byte("<svg/>"))
	w.want(400, "PUT", "/workspaces/nope/picture", file)

	res, data := w.do("GET", "/pictures/person/"+info.ID+"?v="+info.Version, nil)
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/jpeg" || res.Header.Get("X-Content-Type-Options") != "nosniff" ||
		res.Header.Get("Cache-Control") != "private, max-age=86400, immutable" || len(data) == 0 {
		t.Fatalf("get: %d %v", res.StatusCode, res.Header)
	}
	if res, _ := w.do("GET", "/pictures/person/"+info.ID+"?v=old", nil); res.Header.Get("Cache-Control") != "private, no-store" {
		t.Fatalf("another version is not kept: %v", res.Header)
	}

	w.want(204, "DELETE", "/people/me/picture", nil)
	w.want(204, "DELETE", "/people/me/picture", nil)
	w.want(404, "GET", "/pictures/person/"+info.ID, nil)
	want := []string{picture.EventChanged, picture.EventChanged, picture.EventChanged, picture.EventChanged, picture.EventChanged}
	if got := w.rec.Types(); !slices.Equal(got, want) {
		t.Fatalf("removing what is not there tells nothing: %v", got)
	}
}

func TestOthersSeeOnlyWhatTheTeamFinds(t *testing.T) {
	w := newWorld(t)
	file := dot(t)
	for _, path := range []string{"/people/me/picture", "/workspaces/" + w.seen.ID.String() + "/picture", "/workspaces/" + w.hidden.ID.String() + "/picture", "/team/picture"} {
		w.want(200, "PUT", path, file)
	}
	if got := w.kinds(); len(got) != 4 {
		t.Fatalf("ann sees all of hers: %v", got)
	}

	w.as = w.bob
	want := []string{"agent " + w.seen.ID.String(), "person " + w.ann.String(), "team " + w.tenant.String()}
	if got := w.kinds(); !slices.Equal(got, want) {
		t.Fatalf("bob: %v, want %v", got, want)
	}
	w.want(200, "GET", "/pictures/agent/"+w.seen.ID.String(), nil)
	w.want(404, "GET", "/pictures/agent/"+w.hidden.ID.String(), nil)
	w.want(404, "GET", "/pictures/agent/"+identity.NewWorkspaceID().String(), nil)
	w.want(404, "GET", "/pictures/team/"+identity.NewTenantID().String(), nil)
	w.want(404, "PUT", "/workspaces/"+w.seen.ID.String()+"/picture", file)
	w.want(404, "DELETE", "/workspaces/"+w.seen.ID.String()+"/picture", nil)
}

func TestPermissions(t *testing.T) {
	w := newWorld(t)
	file := dot(t)
	w.authz = authfake.Allow()
	w.want(200, "PUT", "/people/me/picture", file) // one's own needs none
	w.want(403, "GET", "/pictures", nil)
	w.want(403, "GET", "/pictures/person/"+w.ann.String(), nil)
	w.want(403, "PUT", "/workspaces/"+w.seen.ID.String()+"/picture", file)
	w.authz = authfake.Allow(permission.RoomRead, permission.WorkspaceWrite)
	w.want(403, "PUT", "/team/picture", file)
	w.want(403, "DELETE", "/team/picture", nil)
}

func TestADeletedAgentHasNoPicture(t *testing.T) {
	w := newWorld(t)
	w.want(200, "PUT", "/workspaces/"+w.seen.ID.String()+"/picture", dot(t))
	gone := w.seen
	at := gone.CreatedAt
	gone.DeletedAt = &at
	if err := w.workspaces.Delete(t.Context(), gone); err != nil {
		t.Fatal(err)
	}
	if got := w.kinds(); len(got) != 0 {
		t.Fatalf("not listed: %v", got)
	}
	w.want(404, "GET", "/pictures/agent/"+w.seen.ID.String(), nil)
	for range 2 {
		if err := w.svc.ForgetAgent(t.Context(), w.tenant, w.seen.ID); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAnAgentMayHaveAMascot(t *testing.T) {
	w := newWorld(t)
	path := "/workspaces/" + w.seen.ID.String()
	octopus := []byte(`{"character":"octopus","color":"lilac","eyes":"round","extra":"sailor"}`)
	w.want(200, "PUT", path+"/picture", dot(t))
	var info picturehttp.Info
	if err := json.Unmarshal(w.want(200, "PUT", path+"/mascot", octopus), &info); err != nil || info.Mascot == nil || info.Mascot.Extra != "sailor" {
		t.Fatalf("set: %+v %v", info, err)
	}
	w.want(404, "GET", "/pictures/agent/"+w.seen.ID.String(), nil) // it is no image
	for _, bad := range []string{`nope`, `{}`, `{"character":"<svg/>","color":"lilac","eyes":"round","extra":"none"}`, `{"character":"a/b","color":"lilac","eyes":"round","extra":"none"}`} {
		w.want(400, "PUT", path+"/mascot", []byte(bad))
	}
	w.want(200, "PUT", "/workspaces/"+w.hidden.ID.String()+"/mascot", octopus)

	w.as = w.bob
	var got struct{ Items []picturehttp.Info }
	if err := json.Unmarshal(w.want(200, "GET", "/pictures", nil), &got); err != nil || len(got.Items) != 1 || got.Items[0].Mascot == nil || *got.Items[0].Mascot != *info.Mascot {
		t.Fatalf("bob sees that of the one he finds: %+v %v", got, err)
	}
	w.want(404, "PUT", path+"/mascot", octopus)

	w.as = w.ann
	w.want(204, "DELETE", path+"/picture", nil)
	w.want(204, "DELETE", "/workspaces/"+w.hidden.ID.String()+"/picture", nil)
	if got := w.kinds(); len(got) != 0 {
		t.Fatalf("removed: %v", got)
	}
	w.authz = authfake.Allow(permission.RoomRead)
	w.want(403, "PUT", path+"/mascot", octopus)
}
