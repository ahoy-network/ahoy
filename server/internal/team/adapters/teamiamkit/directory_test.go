package teamiamkit_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teamiamkit"
)

// fakeIamkit answers the three routes the directory uses.
type fakeIamkit struct {
	members     []map[string]any
	roles       []map[string]any
	rolesStatus int
	refuse      int // answers 401 to this many API calls
	tokens      int
	routes      map[string]answer // by "METHOD /last/segments"; before the others
	bodies      map[string]string // received by routes
	calls       []string          // "METHOD /last/segments body", in order
}

type answer struct {
	status int
	body   any
}

func apiError(status int, code, message string) answer {
	return answer{status, map[string]any{"code": code, "message": message, "http_status": status}}
}

func (f *fakeIamkit) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	reply := func(code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	if strings.HasSuffix(r.URL.Path, "/machine-token") {
		f.tokens++
		reply(200, map[string]any{"access_token": fmt.Sprintf("t%d", f.tokens), "expires_in": 900})
		return
	}
	if f.refuse > 0 {
		f.refuse--
		reply(401, map[string]any{"code": "AUTHORIZATION", "message": "expired", "http_status": 401})
		return
	}
	for route, a := range f.routes {
		method, path, _ := strings.Cut(route, " ")
		if r.Method != method || !strings.HasSuffix(r.URL.Path, path) {
			continue
		}
		raw, _ := io.ReadAll(r.Body)
		if f.bodies == nil {
			f.bodies = map[string]string{}
		}
		f.bodies[route] = string(raw)
		f.calls = append(f.calls, route+" "+string(raw))
		if a.body == nil {
			w.WriteHeader(a.status)
			return
		}
		reply(a.status, a.body)
		return
	}
	switch {
	case strings.HasSuffix(r.URL.Path, "/organizations/"+org+"/members"):
		reply(200, map[string]any{"items": f.members, "page": map[string]any{"total": len(f.members)}})
	case strings.HasSuffix(r.URL.Path, "/effective-roles") && f.rolesStatus != 0:
		reply(f.rolesStatus, map[string]any{"code": "FORBIDDEN", "message": "missing permission", "http_status": f.rolesStatus})
	case strings.HasSuffix(r.URL.Path, "/effective-roles"):
		reply(200, map[string]any{"items": f.roles})
	default:
		reply(404, map[string]any{"code": "NOT_FOUND", "message": r.URL.Path, "http_status": 404})
	}
}

func member(id identity.UserID, active bool) map[string]any {
	return map[string]any{"user_id": id.String(), "active": active}
}

func role(id, resource string, granted bool) map[string]any {
	return map[string]any{"organization_id": org, "role_id": id, "resource_id": resource, "granted": granted}
}

const org = "0e0e0e0e-0000-4000-8000-000000000001"

// oneTeam is a registry with a single team, of the organization org.
type oneTeam struct{ tenant identity.TenantID }

func (o oneTeam) Get(_ context.Context, tenant identity.TenantID) (team.Team, error) {
	id, err := identity.ParseOrganizationID(org)
	if err != nil || tenant != o.tenant {
		return team.Team{}, team.ErrNoTeam()
	}
	return team.Team{Tenant: tenant, Organization: id}, nil
}

func (o oneTeam) FindByOrganization(ctx context.Context, id identity.OrganizationID) (team.Team, error) {
	if id.String() != org {
		return team.Team{}, team.ErrNoTeam()
	}
	return o.Get(ctx, o.tenant)
}

func directory(t *testing.T, f *fakeIamkit, tenant identity.TenantID, secret string) *teamiamkit.Directory {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return teamiamkit.New(teamiamkit.Options{
		URL: srv.URL, Secret: secret, Environment: "env", Resource: "res", Teams: oneTeam{tenant},
		Roles: map[string]string{permission.RoleOwner: "r-owner", permission.RoleAdmin: "r-admin", permission.RoleMember: "r-member", permission.RoleObserver: "r-observer"},
	})
}

func TestStanding(t *testing.T) {
	ctx, tenant := context.Background(), identity.NewTenantID()
	ann, bob := identity.NewUserID(), identity.NewUserID()
	f := &fakeIamkit{
		members: []map[string]any{member(ann, true), member(bob, false)},
		roles:   []map[string]any{role("r-observer", "res", true)},
	}
	d := directory(t, f, tenant, "ik_svc_x")

	got, err := d.Standing(ctx, tenant, ann)
	if err != nil || !got.Active || !got.Has(permission.RoomRead) || got.Has(permission.RoomWrite) {
		t.Fatalf("observer: %+v %v", got, err)
	}
	for name, id := range map[string]identity.UserID{"deactivated": bob, "stranger": identity.NewUserID()} {
		got, err := d.Standing(ctx, tenant, id)
		if err != nil || got.Active || len(got.Permissions) != 0 {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
	if f.tokens != 1 {
		t.Errorf("the token should be reused, got %d", f.tokens)
	}

	f.roles = []map[string]any{role("r-admin", "other", true), role("r-admin", "res", false), role("unknown", "res", true)}
	if got, err := d.Standing(ctx, tenant, ann); err != nil || !got.Active || len(got.Permissions) != 0 {
		t.Errorf("roles that give nothing here: %+v %v", got, err)
	}
}

func TestUnknownIsAnError(t *testing.T) {
	ctx, tenant, ann := context.Background(), identity.NewTenantID(), identity.NewUserID()
	check := func(name string, got team.Standing, err error, want errx.Type) {
		t.Helper()
		var ex *errx.Error
		if !errors.As(err, &ex) || ex.Type != want || got.Active {
			t.Errorf("%s: %+v %v, want %s", name, got, err, want)
		}
	}
	f := &fakeIamkit{members: []map[string]any{member(ann, true)}, rolesStatus: 403}
	got, err := directory(t, f, tenant, "ik_svc_x").Standing(ctx, tenant, ann)
	check("roles refused", got, err, errx.TypeExternal)

	got, err = directory(t, f, tenant, "").Standing(ctx, tenant, ann)
	check("no service account", got, err, errx.TypeBusiness)

	got, err = directory(t, f, tenant, "ik_svc_x").Standing(ctx, identity.NewTenantID(), ann)
	check("another tenant", got, err, errx.TypeNotFound)
}

func TestRefusedTokenIsRenewedOnce(t *testing.T) {
	ctx, tenant, ann := context.Background(), identity.NewTenantID(), identity.NewUserID()
	f := &fakeIamkit{members: []map[string]any{member(ann, true)}, refuse: 1}
	d := directory(t, f, tenant, "ik_svc_x")
	if got, err := d.Active(ctx, tenant); err != nil || len(got) != 1 || got[0] != ann {
		t.Fatalf("after renewing: %v %v", got, err)
	}
	if f.tokens != 2 {
		t.Errorf("tokens: %d, want 2", f.tokens)
	}
	f.refuse = 2
	if _, err := d.Active(ctx, tenant); err == nil {
		t.Error("a second refusal should be an error")
	}
}
