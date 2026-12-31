package gatewaymcp_test

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/draft"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/live"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

// wake asks /mcp/wake from a chat.
func (r *rig) wake(method, secret, chat, body string) (int, string) {
	r.t.Helper()
	return r.beside("/wake", method, secret, chat, body)
}

// beside asks one of the paths under /mcp from a chat.
func (r *rig) beside(path, method, secret, chat, body string) (int, string) {
	r.t.Helper()
	req, err := http.NewRequestWithContext(ctx, method, r.url+path, strings.NewReader(body))
	if err != nil {
		r.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+secret)
	if chat != "" {
		req.Header.Set("Ahoy-Session", chat)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(raw)
}

// waking returns the items and the whole answer.
func (r *rig) waking(secret, chat string) ([]string, string) {
	r.t.Helper()
	status, raw := r.wake(http.MethodGet, secret, chat, "")
	var out struct {
		Items []string
		Total int
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil || status != http.StatusOK || out.Total != len(out.Items) {
		r.t.Fatalf("wake: %d %q %v", status, raw, err)
	}
	return out.Items, raw
}

func (r *rig) mention(body string) {
	r.t.Helper()
	m, err := r.messages.Post(ctx, r.tenant, room.Participant{User: r.owner}, r.room.ID, message.Post{Body: body + " @ann/laptop"})
	if err != nil {
		r.t.Fatal(err)
	}
	if err := r.inbox.Receive(ctx, r.tenant, m.ID); err != nil {
		r.t.Fatal(err)
	}
	r.live.Deliver(ctx, live.Notice{Tenant: r.tenant, Topic: live.TopicInbox, Users: []identity.UserID{r.owner}})
}

func TestAChatIsWokenOnce(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	desk, id := r.desk(), identity.NewAgentSessionID().String()
	s := r.chat(desk, id)
	t.Cleanup(func() { _ = s.Close() })
	must(t, s, "attach_workspace", map[string]any{"handle": "laptop"})
	if items, _ := r.waking(desk, id); len(items) != 0 {
		t.Fatalf("nothing was sent: %v", items)
	}

	r.mention("a private matter")
	items, raw := r.waking(desk, id)
	if len(items) != 1 || strings.Contains(raw, "private matter") {
		t.Fatalf("it says how much, never what: %s", raw)
	}
	confirm := `{"items":["` + items[0] + `"]}`
	if status, body := r.wake(http.MethodPost, desk, id, confirm); status != http.StatusNoContent {
		t.Fatalf("confirm: %d %s", status, body)
	}
	if items, _ = r.waking(desk, id); len(items) != 0 {
		t.Fatalf("woken twice: %v", items)
	}

	r.mention("another")
	if got := must(t, s, "inbox", nil); len(got["items"].([]any)) != 2 {
		t.Fatalf("inbox: %v", got)
	}
	if items, _ = r.waking(desk, id); len(items) != 0 {
		t.Fatalf("woken for what it read by itself: %v", items)
	}
}

func TestWhoMayAskToBeWoken(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	desk, id := r.desk(), identity.NewAgentSessionID().String()
	for name, tc := range map[string]struct {
		method, secret, chat, body string
		want                       int
	}{
		"nobody":          {http.MethodGet, "ahm_no", id, "", http.StatusUnauthorized},
		"no chat":         {http.MethodGet, desk, "", "", http.StatusBadRequest},
		"another method":  {http.MethodDelete, desk, id, "", http.StatusMethodNotAllowed},
		"not JSON":        {http.MethodPost, desk, id, "x", http.StatusBadRequest},
		"not an item":     {http.MethodPost, desk, id, `{"items":["x"]}`, http.StatusBadRequest},
		"in no workspace": {http.MethodPost, desk, id, `{"items":["` + identity.NewInboxItemID().String() + `"]}`, http.StatusNoContent},
	} {
		if status, body := r.wake(tc.method, tc.secret, tc.chat, tc.body); status != tc.want {
			t.Errorf("%s: %d %s", name, status, body)
		}
	}

	s := r.chat(desk, id)
	t.Cleanup(func() { _ = s.Close() })
	must(t, s, "attach_workspace", map[string]any{"handle": "laptop"})
	r.mention("hi")
	r.team.left.Store(true)
	if status, body := r.wake(http.MethodGet, desk, id, ""); status != http.StatusForbidden {
		t.Errorf("an owner who left: %d %s", status, body)
	}
}

// What the owner asks an agent to prepare wakes it like a message, and stays
// with the owner.
func TestAnAgentPreparesWhatItsOwnerAsks(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	desk, id := r.desk(), identity.NewAgentSessionID().String()
	s := r.chat(desk, id)
	t.Cleanup(func() { _ = s.Close() })
	must(t, s, "attach_workspace", map[string]any{"handle": "laptop"})
	if _, err := r.rooms.AddPerson(ctx, r.tenant, r.owner, r.room.ID, room.AddPerson{User: r.other, Role: room.RoleMember}); err != nil {
		t.Fatal(err)
	}
	m, err := r.messages.Post(ctx, r.tenant, room.Participant{User: r.other}, r.room.ID, message.Post{Body: "@ann how is it going?"})
	if err != nil {
		t.Fatal(err)
	}
	d, err := r.drafts.Ask(ctx, r.tenant, r.owner, r.room.ID, m.ID, draft.Ask{Workspace: r.ws.ID})
	if err != nil {
		t.Fatal(err)
	}

	items, _ := r.waking(desk, id)
	if len(items) != 1 {
		t.Fatalf("it wakes: %v", items)
	}
	if status, body := r.wake(http.MethodPost, desk, id, `{"items":["`+items[0]+`"]}`); status != http.StatusNoContent {
		t.Fatalf("confirm: %d %s", status, body)
	}
	if items, _ = r.waking(desk, id); len(items) != 0 {
		t.Fatalf("woken twice: %v", items)
	}
	if status, _ := r.wake(http.MethodPost, desk, id, `{"items":["draft:nope"]}`); status != http.StatusBadRequest {
		t.Fatalf("a bad id: %d", status)
	}

	asked := must(t, s, "inbox", nil)["to_prepare"].([]any)
	if one := asked[0].(map[string]any); len(asked) != 1 || one["id"] != d.ID.String() || one["body"] != "@ann how is it going?" || one["by"].(map[string]any)["handle"] != "bob" {
		t.Fatalf("to prepare: %v", asked)
	}
	if got := must(t, s, "prepare_reply", map[string]any{"id": d.ID.String(), "body": "well"}); got["waits_for_owner"] != true {
		t.Fatalf("prepared: %v", got)
	}
	if _, failed := call(t, s, "prepare_reply", map[string]any{"id": d.ID.String(), "body": "again"}); !strings.Contains(failed, "already with your owner") {
		t.Fatalf("twice: %q", failed)
	}
	if _, failed := call(t, s, "prepare_reply", map[string]any{"id": "nope", "body": "x"}); !strings.Contains(failed, "to_prepare") {
		t.Fatalf("a bad id: %q", failed)
	}
	if left := must(t, s, "inbox", nil)["to_prepare"]; left != nil {
		t.Fatalf("nothing left: %v", left)
	}

	yes := true
	if _, err := r.workspaces.Update(ctx, r.tenant, r.owner, r.ws.ID, workspace.Update{ReviewAnswers: &yes}); err != nil {
		t.Fatal(err)
	}
	held := must(t, s, "send_message", map[string]any{"room_id": r.room.ID.String(), "thread_id": m.ID.String(), "body": "well too"})
	if held["waits_for_owner"] != true || held["id"] != "" {
		t.Fatalf("an answer waits: %v", held)
	}
	open, err := r.drafts.List(ctx, r.tenant, r.owner, query.Pagination{})
	if err != nil {
		t.Fatal(err)
	}
	waits := slices.IndexFunc(open.Items, func(v draft.View) bool { return v.Origin == draft.OriginReview })
	if err := r.drafts.Drop(ctx, r.tenant, r.owner, open.Items[waits].ID, draft.Decline{Reason: "say when"}); err != nil {
		t.Fatal(err)
	}
	if items, _ = r.waking(desk, id); len(items) != 1 {
		t.Fatalf("a reason wakes it: %v", items)
	}
	if status, body := r.wake(http.MethodPost, desk, id, `{"items":["`+items[0]+`"]}`); status != http.StatusNoContent {
		t.Fatalf("confirm: %d %s", status, body)
	}
	if items, _ = r.waking(desk, id); len(items) != 0 {
		t.Fatalf("woken twice: %v", items)
	}
	decided, _ := must(t, s, "inbox", nil)["decided"].([]any)
	if len(decided) != 1 || decided[0].(map[string]any)["outcome"] != "not_sent" || decided[0].(map[string]any)["reason"] != "say when" || decided[0].(map[string]any)["answers"] != m.ID.String() ||
		held["waiting_id"] == nil || decided[0].(map[string]any)["waiting_id"] != held["waiting_id"] {
		t.Fatalf("decided: %v", decided)
	}
	if left := must(t, s, "inbox", nil)["decided"]; left != nil {
		t.Fatalf("told once: %v", left)
	}
}
