package workspacehttp_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/auth/adapters/authfake"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teamfake"
)

func TestTransferGivesABotToAnotherPerson(t *testing.T) {
	app := newApp(t, full())
	_, bot := do(t, app, "POST", "/api/v1/workspaces", "alice", `{"handle":"helper","name":"Helper","bot":true}`)
	_, plain := do(t, app, "POST", "/api/v1/workspaces", "alice", `{"handle":"plain","name":"Plain"}`)
	path, to := "/api/v1/workspaces/"+bot["id"].(string)+"/transfer", `{"user_id":"`+bob.String()+`"}`

	for name, tc := range map[string]struct {
		path, user, body string
		status           int
	}{
		"not a bot":      {"/api/v1/workspaces/" + plain["id"].(string) + "/transfer", "alice", to, 422},
		"to oneself":     {path, "alice", `{"user_id":"` + alice.String() + `"}`, 400},
		"not the owner":  {path, "bob", to, 404},
		"not an id":      {"/api/v1/workspaces/nope/transfer", "alice", to, 404},
		"not json":       {path, "alice", `{`, 400},
		"nobody is told": {path, "alice", `{}`, 400},
	} {
		if res, body := do(t, app, "POST", tc.path, tc.user, tc.body); res.StatusCode != tc.status {
			t.Errorf("%s: %d %v", name, res.StatusCode, body)
		}
	}
	if res, _ := do(t, app, "POST", path, "alice", to); res.StatusCode != 204 {
		t.Fatalf("transfer: %d", res.StatusCode)
	}
	if res, _ := do(t, app, "GET", "/api/v1/workspaces/"+bot["id"].(string), "bob", ""); res.StatusCode != 200 {
		t.Fatalf("bob has it: %d", res.StatusCode)
	}
	if res, _ := do(t, app, "POST", path, "alice", to); res.StatusCode != 404 {
		t.Fatalf("alice no longer does: %d", res.StatusCode)
	}
	readOnly := newApp(t, authfake.Allow(permission.WorkspaceRead))
	if res, _ := do(t, readOnly, "POST", path, "bob", to); res.StatusCode != 403 {
		t.Fatalf("needs write: %d", res.StatusCode)
	}
}

func TestAnAdministratorHandsOverBotsWithNobodyInCharge(t *testing.T) {
	people := teamfake.New(alice, bob)
	app := newTeamApp(t, authfake.Allow(permission.WorkspaceRead, permission.WorkspaceWrite, permission.AdminAccess), people)
	_, bot := do(t, app, "POST", "/api/v1/workspaces", "alice", `{"handle":"helper","name":"Helper","bot":true}`)
	path := "/api/v1/admin/bots/" + bot["id"].(string) + "/transfer"
	to := `{"user_id":"` + bob.String() + `"}`

	if _, body := do(t, app, "GET", "/api/v1/admin/bots/ownerless", "bob", ""); body["items"] == nil || len(body["items"].([]any)) != 0 {
		t.Fatalf("alice is in the server: %v", body)
	}
	if res, _ := do(t, app, "POST", path, "bob", to); res.StatusCode != 404 {
		t.Fatalf("alice is in the server: %d", res.StatusCode)
	}
	people.Remove(alice)
	res, body := do(t, app, "GET", "/api/v1/admin/bots/ownerless", "bob", "")
	items, _ := body["items"].([]any)
	if res.StatusCode != 200 || len(items) != 1 || items[0].(map[string]any)["id"] != bot["id"] {
		t.Fatalf("ownerless: %d %v", res.StatusCode, body)
	}
	if res, _ := do(t, app, "POST", path, "bob", to); res.StatusCode != 204 {
		t.Fatalf("transfer: %d", res.StatusCode)
	}
	if _, body := do(t, app, "GET", "/api/v1/admin/bots/ownerless", "bob", ""); len(body["items"].([]any)) != 0 {
		t.Fatalf("it has someone in charge: %v", body)
	}

	plain := newTeamApp(t, full(), people)
	if res, _ := do(t, plain, "GET", "/api/v1/admin/bots/ownerless", "bob", ""); res.StatusCode != 403 {
		t.Fatalf("list needs AdminAccess: %d", res.StatusCode)
	}
	if res, _ := do(t, plain, "POST", path, "bob", to); res.StatusCode != 403 {
		t.Fatalf("transfer needs AdminAccess: %d", res.StatusCode)
	}
}
