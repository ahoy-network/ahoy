package gatewaymcp_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey"
)

type kit struct {
	Mark  string
	Items []struct {
		ID, Title, URL string
		Headers        map[string]string
		At             string
	}
}

func TestABotAsksForItsTools(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	bot, err := r.workspaces.Create(ctx, r.tenant, r.owner, workspace.Create{Handle: "helper", Name: "Helper", Bot: true})
	if err != nil {
		t.Fatal(err)
	}
	k, err := r.keys.Create(ctx, r.tenant, r.owner, bot.ID, workspacekey.Create{Name: "bot"})
	if err != nil {
		t.Fatal(err)
	}
	tool, err := r.tools.Add(ctx, r.tenant, r.owner, "github")
	if err != nil {
		t.Fatal(err)
	}
	chat := identity.NewAgentSessionID().String()
	s := r.chat(k.Secret, chat)
	t.Cleanup(func() { _ = s.Close() })
	ask := func(have string) kit {
		t.Helper()
		status, raw := r.besideOf(s, "/tools?rules=1&have="+url.QueryEscape(have), http.MethodGet, k.Secret, chat, "")
		var out kit
		if err := json.Unmarshal([]byte(raw), &out); err != nil || status != http.StatusOK {
			t.Fatalf("%d %s", status, raw)
		}
		return out
	}
	none := ask("")
	if len(none.Items) != 0 || none.Mark == "" || ask(none.Mark).Mark != none.Mark {
		t.Fatalf("it has %+v", none)
	}
	secret := "ghp_1"
	if _, err := r.tools.Connect(ctx, r.tenant, r.owner, bot.ID, tool.ID, bottool.Connect{Values: map[string]*string{"authorization": &secret}}); err != nil {
		t.Fatal(err)
	}
	got := ask(none.Mark)
	if len(got.Items) != 1 || got.Items[0].Headers["Authorization"] != "Bearer ghp_1" || got.Items[0].Title != "GitHub" || got.Mark == none.Mark {
		t.Fatalf("it has %+v", got)
	}

	told := func(secret, state string) int {
		status, _ := r.besideOf(s, "/tools", http.MethodPost, secret, chat, `{"id":"`+tool.ID.String()+`","at":"`+got.Items[0].At+`","state":"`+state+`","tools":7}`)
		return status
	}
	if status := told(k.Secret, "ok"); status != http.StatusNoContent {
		t.Fatalf("it cannot tell: %d", status)
	}
	if status := told(k.Secret, "great"); status != http.StatusBadRequest {
		t.Errorf("it says anything: %d", status)
	}
	all, err := r.tools.Of(ctx, r.tenant, r.owner, bot.ID)
	if err != nil || all[0].Connected.State != bottool.StateOK || all[0].Connected.Count != 7 {
		t.Fatalf("its owner sees %+v, %v", all, err)
	}

	// Nobody else is given them: not even the machine of who wrote the key.
	for name, other := range map[string]string{"an agent": r.newKey().Secret, "a machine": r.desk()} {
		if status, raw := r.besideOf(s, "/tools", http.MethodGet, other, chat, ""); status != http.StatusForbidden {
			t.Errorf("%s: %d %s", name, status, raw)
		}
		if status := told(other, "denied"); status != http.StatusForbidden {
			t.Errorf("%s tells: %d", name, status)
		}
	}
	if res := r.post("/tools", "Bearer an-app"); res.StatusCode != http.StatusForbidden && res.StatusCode != http.StatusUnauthorized {
		t.Errorf("an app: %d", res.StatusCode)
	}
	r.team.left.Store(true)
	if status, _ := r.besideOf(s, "/tools", http.MethodGet, k.Secret, chat, ""); status != http.StatusForbidden {
		t.Errorf("an owner who left: %d", status)
	}
}

// What a bot may not do by itself is asked, done once and forgotten.
func TestABotAsksForATool(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	bot, err := r.workspaces.Create(ctx, r.tenant, r.owner, workspace.Create{Handle: "bill", Name: "Bill", Bot: true})
	if err != nil {
		t.Fatal(err)
	}
	k, err := r.keys.Create(ctx, r.tenant, r.owner, bot.ID, workspacekey.Create{Name: "bot"})
	if err != nil {
		t.Fatal(err)
	}
	tool, err := r.tools.Add(ctx, r.tenant, r.owner, "deepwiki")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.tools.Connect(ctx, r.tenant, r.owner, bot.ID, tool.ID, bottool.Connect{}); err != nil {
		t.Fatal(err)
	}
	chat := identity.NewAgentSessionID().String()
	s := r.chat(k.Secret, chat)
	t.Cleanup(func() { _ = s.Close() })
	dm, err := r.rooms.OpenDM(ctx, r.tenant, r.owner, room.OpenDM{Workspace: bot.ID})
	if err != nil {
		t.Fatal(err)
	}
	said, err := r.messages.Post(ctx, r.tenant, room.Participant{User: r.owner}, dm.ID, message.Post{Body: "do it"})
	if err != nil {
		t.Fatal(err)
	}
	put := func(body string) int {
		t.Helper()
		status, _ := r.besideOf(s, "/tools", http.MethodPut, k.Secret, chat, body)
		return status
	}
	ask := func(room, message, action string) int {
		return put(fmt.Sprintf(`{"do":"ask","tool":%q,"room_id":%q,"message_id":%q,"action":%q,"arguments":{"a":1}}`, tool.ID, room, message, action))
	}
	given := func(path string) string {
		t.Helper()
		_, raw := r.besideOf(s, path, http.MethodGet, k.Secret, chat, "")
		return raw
	}
	// A program from before there were rules is not given it.
	if raw := given("/tools?have=x"); strings.Contains(raw, tool.ID.String()) {
		t.Errorf("without rules it has %s", raw)
	}
	if raw := given("/tools?rules=1&have=x"); !strings.Contains(raw, `"changes":"ask"`) || !strings.Contains(raw, `"ask_question":"free"`) {
		t.Errorf("its rules are %s", raw)
	}
	if status := ask(dm.ID.String(), identity.NewMessageID().String(), "write"); status != http.StatusNotFound {
		t.Errorf("about a message that is not there: %d", status)
	}
	if status := put(fmt.Sprintf(`{"do":"ask","tool":%q,"room_id":%q,"message_id":%q,"thread_id":%q,"action":"write"}`, tool.ID, dm.ID, said.ID, identity.NewMessageID())); status != http.StatusBadRequest {
		t.Errorf("in a thread of another message: %d", status)
	}
	if status := ask(dm.ID.String(), said.ID.String(), "write"); status != http.StatusNoContent {
		t.Fatalf("it cannot ask: %d", status)
	}
	asked, err := r.tools.Asked(ctx, r.tenant, r.owner)
	if err != nil || len(asked) != 1 || asked[0].Message != said.ID || string(asked[0].Arguments) != `{"a":1}` {
		t.Fatalf("its owner sees %+v, %v", asked, err)
	}
	id := asked[0].ID
	step := func(do string) int { return put(fmt.Sprintf(`{"do":%q,"id":%q}`, do, id)) }
	if status := step("start"); status != http.StatusNotFound {
		t.Errorf("it begins without an answer: %d", status)
	}
	if err := r.tools.Decide(ctx, r.tenant, r.owner, id, bottool.Decision{Approve: true}); err != nil {
		t.Fatal(err)
	}
	if raw := given("/tools?rules=1&have=x"); !strings.Contains(raw, `"state":"approved"`) || !strings.Contains(raw, `"arguments":{"a":1}`) {
		t.Errorf("it is told %s", raw)
	}
	for i, tc := range []struct {
		do   string
		want int
	}{{"approve", 400}, {"start", 204}, {"start", 404}, {"end", 204}, {"end", 404}} {
		if status := step(tc.do); status != tc.want {
			t.Errorf("%d, %s: %d", i, tc.do, status)
		}
	}
	if status, _ := r.besideOf(s, "/tools", http.MethodPut, r.newKey().Secret, chat, `{"do":"end","id":"`+id.String()+`"}`); status != http.StatusForbidden {
		t.Errorf("an agent: %d", status)
	}
}
