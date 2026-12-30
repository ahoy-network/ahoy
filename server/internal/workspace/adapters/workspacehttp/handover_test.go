package workspacehttp_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/auth/adapters/authfake"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teamfake"
)

func admin() authfake.Authorizer {
	return authfake.Allow(permission.WorkspaceRead, permission.WorkspaceWrite, permission.AdminAccess)
}

func TestOnlyAnAdministratorMakesABot(t *testing.T) {
	const helper = `{"handle":"helper","name":"Helper"}`
	res, bot := do(t, newApp(t, admin()), "POST", "/api/v1/admin/bots", "alice", helper)
	if res.StatusCode != 201 || bot["bot"] != true {
		t.Fatalf("an administrator: %d %v", res.StatusCode, bot)
	}
	member := newApp(t, full())
	if res, _ := do(t, member, "POST", "/api/v1/admin/bots", "alice", helper); res.StatusCode != 403 {
		t.Fatalf("a member: %d", res.StatusCode)
	}
	if res, _ := do(t, member, "POST", "/api/v1/workspaces", "alice", `{"handle":"helper","name":"Helper","bot":true}`); res.StatusCode != 403 {
		t.Fatalf("a member, among their agents: %d", res.StatusCode)
	}
}

func TestTransferGivesABotToAnotherPerson(t *testing.T) {
	app := newApp(t, admin())
	_, bot := do(t, app, "POST", "/api/v1/admin/bots", "alice", `{"handle":"helper","name":"Helper"}`)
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

func TestAnAdministratorLooksAfterEveryBot(t *testing.T) {
	people := teamfake.New(alice, bob)
	app := newTeamApp(t, admin(), people)
	_, bot := do(t, app, "POST", "/api/v1/admin/bots", "alice", `{"handle":"helper","name":"Helper"}`)
	_, agent := do(t, app, "POST", "/api/v1/workspaces", "alice", `{"handle":"plain","name":"Plain"}`)
	path := "/api/v1/admin/bots/" + bot["id"].(string)
	to := `{"user_id":"` + bob.String() + `"}`
	listed := func() map[string]any {
		t.Helper()
		res, body := do(t, app, "GET", "/api/v1/admin/bots", "bob", "")
		items, _ := body["items"].([]any)
		if res.StatusCode != 200 || len(items) != 1 {
			t.Fatalf("only the bot: %d %v", res.StatusCode, body)
		}
		return items[0].(map[string]any)
	}

	if got := listed(); got["id"] != bot["id"] || got["owner_id"] != alice.String() || got["ownerless"] != false {
		t.Fatalf("listed: %v", got)
	}
	people.Remove(alice)
	if got := listed(); got["ownerless"] != true {
		t.Fatalf("alice left: %v", got)
	}
	if res, _ := do(t, app, "POST", path+"/transfer", "bob", to); res.StatusCode != 204 {
		t.Fatalf("transfer: %d", res.StatusCode)
	}
	if got := listed(); got["ownerless"] != false || got["owner_id"] != bob.String() {
		t.Fatalf("it has someone in charge: %v", got)
	}

	plain := newTeamApp(t, full(), people)
	for _, ask := range [][2]string{{"GET", "/api/v1/admin/bots"}, {"POST", path + "/transfer"}, {"DELETE", path}} {
		if res, _ := do(t, plain, ask[0], ask[1], "bob", to); res.StatusCode != 403 {
			t.Fatalf("%s needs AdminAccess: %d", ask[0], res.StatusCode)
		}
	}
	if res, _ := do(t, app, "DELETE", "/api/v1/admin/bots/"+agent["id"].(string), "bob", ""); res.StatusCode != 404 {
		t.Fatalf("the agent of a person: %d", res.StatusCode)
	}
	if res, _ := do(t, app, "DELETE", path, "bob", ""); res.StatusCode != 204 {
		t.Fatalf("remove: %d", res.StatusCode)
	}
	if _, body := do(t, app, "GET", "/api/v1/admin/bots", "bob", ""); body["items"] == nil || len(body["items"].([]any)) != 0 {
		t.Fatalf("it is gone: %v", body)
	}
}
