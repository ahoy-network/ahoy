package machinehttp_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/auth"
	"github.com/ahoy-network/ahoy/server/internal/auth/adapters/authfake"
	"github.com/ahoy-network/ahoy/server/internal/auth/authsvc"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/machine/adapters/machinehttp"
	"github.com/ahoy-network/ahoy/server/internal/machine/adapters/machinemem"
	"github.com/ahoy-network/ahoy/server/internal/machine/machinesvc"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/person/adapters/personmem"
	"github.com/ahoy-network/ahoy/server/internal/person/personsvc"
	"github.com/ahoy-network/ahoy/server/internal/platform"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/gofiber/fiber/v3"
)

var (
	tenant = platform.Tenant{ID: identity.NewTenantID(), Name: "Acme"}
	ann    = identity.NewUserID()
	bob    = identity.NewUserID()
)

var abroad = identity.NewTenantID()

// places says ann is in two servers. In the second she has no profile yet.
type places struct{ team.Places }

func (places) Mine(_ context.Context, user identity.UserID) ([]team.Team, error) {
	if user != ann {
		return nil, nil
	}
	return []team.Team{{Tenant: tenant.ID, Slug: "acme", Name: "Acme"}, {Tenant: abroad, Slug: "labs", Name: "Labs"}}, nil
}

type rig struct {
	t   *testing.T
	app *fiber.App
	idp *authfake.Provider
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{t: t, idp: authfake.NewProvider()}
	log, quiet := slog.New(slog.NewTextHandler(io.Discard, nil)), &eventtest.Recorder{}
	people := personmem.New()
	if _, err := people.Create(context.Background(), person.Person{Tenant: tenant.ID, User: ann, Handle: "ann", Profile: person.Profile{Name: "Ann"}, Email: "ann@acme.test"}); err != nil {
		t.Fatal(err)
	}
	signIns := authsvc.New(r.idp, authfake.Verifier{P: r.idp}, authfake.NewRepository(), platformoss.SingleTenant{Tenant: tenant}, txn.Inline{}, quiet,
		authsvc.Options{SessionTTL: time.Hour}, log)
	svc := machinesvc.New(machinesvc.Deps{Repository: machinemem.New(), Tx: txn.Inline{}, Events: quiet})
	h := machinehttp.New(machinehttp.Deps{Commands: svc, Queries: svc, SignIns: signIns, People: personsvc.New(people, txn.Inline{}, quiet), Places: places{}})
	r.app = fiber.New(fiber.Config{ErrorHandler: httpx.ErrorHandler(log)})
	h.RegisterPublic(r.app.Group("/auth"))
	h.Register(r.app.Group("/api/v1", func(c fiber.Ctx) error {
		who := map[string]identity.UserID{"ann": ann, "bob": bob}[c.Get("X-Test-User")]
		httpx.SetPrincipal(c, identity.Principal{User: who, Tenant: tenant.ID})
		return c.Next()
	}), nil)
	return r
}

// do sends a request; as is a user of the web ("ann") or a credential ("ahm_…").
func (r *rig) do(want int, method, path, as, body string, out any) (*http.Response, string) {
	r.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if strings.HasPrefix(as, "ahm_") {
		req.Header.Set("Authorization", "Bearer "+as)
	} else {
		req.Header.Set("X-Test-User", as)
	}
	res, err := r.app.Test(req)
	if err != nil {
		r.t.Fatal(err)
	}
	raw, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != want {
		r.t.Fatalf("%s %s: %d %s, want %d", method, path, res.StatusCode, raw, want)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			r.t.Fatalf("%s %s: %v in %s", method, path, err, raw)
		}
	}
	return res, string(raw)
}

func (r *rig) signIn(name string) machinehttp.Issued {
	r.t.Helper()
	var d machinehttp.Device
	r.do(200, "POST", "/auth/device", "", "", &d)
	r.idp.Approved[d.DeviceCode] = authfake.Identity{User: ann, Org: identity.NewOrganizationID(), Name: "Ann", Email: "ann@acme.test"}
	var got machinehttp.Issued
	r.do(201, "POST", "/auth/device/token", "", `{"device_code":"`+d.DeviceCode+`","name":"`+name+`"}`, &got)
	return got
}

func TestSignInFromAProgram(t *testing.T) {
	r := newRig(t)
	var d machinehttp.Device
	res, _ := r.do(200, "POST", "/auth/device", "", "", &d)
	if d.DeviceCode == "" || d.UserCode == "" || d.VerificationURI == "" || d.ExpiresIn != 600 || d.Interval != 5 || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("device: %+v", d)
	}
	var refusal struct{ Error struct{ Code string } }
	body := `{"device_code":"` + d.DeviceCode + `","name":"desk"}`
	r.do(422, "POST", "/auth/device/token", "", body, &refusal)
	if refusal.Error.Code != auth.CodeDevicePending {
		t.Fatalf("pending: %+v", refusal)
	}

	// A bad name must not spend the approved code.
	r.idp.Approved[d.DeviceCode] = authfake.Identity{User: ann, Org: identity.NewOrganizationID(), Name: "Ann", Email: "ann@acme.test"}
	r.do(400, "POST", "/auth/device/token", "", `{"device_code":"`+d.DeviceCode+`","name":" "}`, nil)
	r.do(400, "POST", "/auth/device/token", "", `{`, nil)

	var got machinehttp.Issued
	res, _ = r.do(201, "POST", "/auth/device/token", "", body, &got)
	if !strings.HasPrefix(got.Secret, "ahm_") || got.Machine.Name != "desk" || got.User.Email != "ann@acme.test" || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("issued: %+v", got)
	}
	var me machinehttp.Whoami
	r.do(200, "GET", "/auth/device", got.Secret, "", &me)
	if me.Machine != "desk" || me.User.Handle != "ann" {
		t.Fatalf("whoami: %+v", me)
	}
	want := []machinehttp.Server{{Slug: "acme", Name: "Acme", Handle: "ann"}, {Slug: "labs", Name: "Labs"}}
	if !slices.Equal(me.Servers, want) {
		t.Fatalf("servers: %+v", me.Servers)
	}
}

func TestSignOutEndsTheCredential(t *testing.T) {
	r := newRig(t)
	got := r.signIn("desk")
	r.do(204, "POST", "/auth/device/logout", got.Secret, "", nil)
	for _, as := range []string{got.Secret, "ahm_nonsense", ""} {
		r.do(401, "GET", "/auth/device", as, "", nil)
		r.do(401, "POST", "/auth/device/logout", as, "", nil)
	}
}

func TestEachPersonManagesTheirOwnMachines(t *testing.T) {
	r := newRig(t)
	got := r.signIn("desk")
	var list struct{ Items []machinehttp.Machine }
	_, raw := r.do(200, "GET", "/api/v1/machines", "ann", "", &list)
	if len(list.Items) != 1 || list.Items[0].ID != got.Machine.ID || strings.Contains(raw, got.Secret) {
		t.Fatalf("list: %s", raw)
	}
	r.do(200, "GET", "/api/v1/machines", "bob", "", &list)
	if len(list.Items) != 0 {
		t.Fatalf("bob sees %+v", list)
	}
	r.do(404, "DELETE", "/api/v1/machines/"+got.Machine.ID, "bob", "", nil)
	r.do(404, "DELETE", "/api/v1/machines/nope", "ann", "", nil)
	r.do(200, "GET", "/auth/device", got.Secret, "", nil)

	var revoked machinehttp.Machine
	r.do(200, "DELETE", "/api/v1/machines/"+got.Machine.ID, "ann", "", &revoked)
	if revoked.RevokedAt == nil {
		t.Fatalf("revoked: %+v", revoked)
	}
	for path, want := range map[string]int{"/api/v1/machines": 0, "/api/v1/machines?former=true": 1} {
		if _, raw := r.do(200, "GET", path, "ann", "", &list); len(list.Items) != want {
			t.Fatalf("%s after signing out: %s", path, raw)
		}
	}
	r.do(401, "GET", "/auth/device", got.Secret, "", nil)
}

func TestThePersonLimitsAMachineToOneServer(t *testing.T) {
	r := newRig(t)
	got := r.signIn("desk")
	path := "/api/v1/machines/" + got.Machine.ID
	var m machinehttp.Machine
	r.do(200, "PATCH", path, "ann", `{"server":"labs"}`, &m)
	if !m.Limited || m.Server != "labs" {
		t.Fatalf("limited: %+v", m)
	}
	var me machinehttp.Whoami
	r.do(200, "GET", "/auth/device", got.Secret, "", &me)
	if !me.Limited || len(me.Servers) != 1 || me.Servers[0].Slug != "labs" || me.User.Handle != "" {
		t.Fatalf("whoami: %+v", me)
	}
	r.do(400, "PATCH", path, "ann", `{"server":"nope"}`, nil)
	r.do(400, "PATCH", path, "ann", `{}`, nil) // it must not lift the limit
	r.do(404, "PATCH", path, "bob", `{"server":""}`, nil)
	r.do(405, "PATCH", "/auth/device", got.Secret, `{"server":""}`, nil) // the machine cannot lift it
	var list struct{ Items []machinehttp.Machine }
	r.do(200, "GET", "/api/v1/machines", "ann", "", &list)
	if len(list.Items) != 1 || list.Items[0].Server != "labs" {
		t.Fatalf("list: %+v", list)
	}
	m = machinehttp.Machine{}
	r.do(200, "PATCH", path, "ann", `{"server":""}`, &m)
	if m.Limited || m.Server != "" {
		t.Fatalf("lifted: %+v", m)
	}
}
