package noticehttp_test

import (
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/notice/adapters/noticehttp"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/gofiber/fiber/v3"
)

func TestTheConnectorsOfTheServer(t *testing.T) {
	r := newRig(t)
	needs := map[string]bool{}
	api := r.app.Group("/api", func(c fiber.Ctx) error {
		httpx.SetPrincipal(c, identity.Principal{Tenant: r.tenant, User: r.ann})
		return c.Next()
	})
	noticehttp.New(r.svc, r.svc, r.svc, r.svc, "https://ahoy.test", 0).Register(api, func(p permission.Permission) fiber.Handler {
		return func(c fiber.Ctx) error {
			needs[c.Method()+" "+string(p)] = true
			return c.Next()
		}
	})
	call := func(want int, method, path, body string) map[string]any {
		t.Helper()
		req := httptest.NewRequest(method, "/api"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		res, err := r.app.Test(req)
		r.ok(err)
		defer func() { _ = res.Body.Close() }()
		raw, _ := io.ReadAll(res.Body)
		if res.StatusCode != want {
			t.Fatalf("%s %s: %d %s, want %d", method, path, res.StatusCode, raw, want)
		}
		out := map[string]any{}
		_ = json.Unmarshal(raw, &out)
		return out
	}
	inRoom := "/rooms/" + r.sales.ID.String() + "/notices"
	call(403, "POST", inRoom, `{"name":"WhatsApp","kind":"app"}`)
	call(201, "POST", inRoom, `{"name":"Sentry"}`)
	call(400, "POST", "/admin/connectors", `{"name":"WhatsApp","kind":"app"}`)
	clear(needs)
	made := call(201, "POST", "/admin/connectors", `{"name":"WhatsApp","kind":"app","room_id":"`+r.sales.ID.String()+`"}`)
	key, _ := made["key"].(string)
	id, _ := made["id"].(string)
	if !strings.HasPrefix(key, "ahc_") {
		t.Fatalf("got %v", made)
	}
	listed := call(200, "GET", "/admin/connectors", "")
	items, _ := listed["items"].([]any)
	first, _ := items[0].(map[string]any)
	place, _ := first["room"].(map[string]any)
	if len(items) != 2 || first["name"] != "WhatsApp" || place["slug"] != "sales" || place["manages"] != true {
		t.Fatalf("got %v", listed)
	}
	source, err := r.svc.Authenticate(t.Context(), key)
	r.ok(err)
	_, err = r.svc.Pair(t.Context(), source, notice.Pair{State: notice.PairingNeeded})
	r.ok(err)
	if got := call(200, "POST", "/admin/connectors/"+id+"/pairing", ""); got["state"] != "needed" {
		t.Fatalf("got %v", got)
	}
	other, err := r.rooms.Create(t.Context(), r.tenant, r.ann, room.Settings{Slug: "help", Name: "Help"})
	r.ok(err)
	call(400, "PUT", "/admin/connectors/"+id+"/room", `{"room_id":"help"}`)
	call(204, "PUT", "/admin/connectors/"+id+"/room", `{"room_id":"`+other.ID.String()+`"}`)
	call(404, "DELETE", "/admin/connectors/nothing", "")
	call(204, "DELETE", "/admin/connectors/"+id, "")
	for need := range needs {
		if !strings.HasSuffix(need, " "+string(permission.AdminAccess)) {
			t.Errorf("%s is not only for administrators", need)
		}
	}
}
