package gatewaymcp_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

func TestAProgramAsksForWhatTheOwnerWrote(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	desk, id := r.desk(), identity.NewAgentSessionID().String()
	s := r.chat(desk, id)
	t.Cleanup(func() { _ = s.Close() })
	must(t, s, "attach_workspace", map[string]any{"handle": "laptop"})
	dm, err := r.rooms.OpenDM(ctx, r.tenant, r.owner, room.OpenDM{Workspace: r.ws.ID})
	if err != nil {
		t.Fatal(err)
	}
	m, err := r.messages.Post(ctx, r.tenant, room.Participant{User: r.owner}, dm.ID, message.Post{Body: "run the tests"})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.inbox.Receive(ctx, r.tenant, m.ID); err != nil {
		t.Fatal(err)
	}

	if _, raw := r.wake(http.MethodGet, desk, id, ""); strings.Contains(raw, "run the tests") || strings.Contains(raw, "direct") {
		t.Fatalf("a program that does not ask gets the notice of always: %s", raw)
	}
	_, raw := r.beside("/wake?direct=1", http.MethodGet, desk, id, "")
	var out struct {
		Items  []string
		Direct *struct{ Item, Message, Text string }
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out.Direct == nil || out.Direct.Text != "run the tests" || out.Direct.Message != m.ID.String() || out.Direct.Item != out.Items[0] {
		t.Fatalf("what the owner wrote: %s %v", raw, err)
	}

	for name, tc := range map[string]struct {
		method, secret, body string
		want                 int
	}{
		"nobody":         {http.MethodPost, "ahm_no", `{}`, http.StatusUnauthorized},
		"another method": {http.MethodGet, desk, "", http.StatusMethodNotAllowed},
		"not JSON":       {http.MethodPost, desk, "x", http.StatusBadRequest},
		"not an item":    {http.MethodPost, desk, `{"item":"x","text":"y"}`, http.StatusBadRequest},
		"another item":   {http.MethodPost, desk, `{"item":"` + identity.NewInboxItemID().String() + `","text":"y"}`, http.StatusNotFound},
		"too long":       {http.MethodPost, desk, `{"item":"` + out.Direct.Item + `","text":"` + strings.Repeat("y", message.MaxBodyLen+1) + `"}`, http.StatusBadRequest},
		"the answer":     {http.MethodPost, desk, `{"item":"` + out.Direct.Item + `","text":"they pass"}`, http.StatusNoContent},
	} {
		if status, body := r.beside("/answer", tc.method, tc.secret, id, tc.body); status != tc.want {
			t.Errorf("%s: %d %s", name, status, body)
		}
	}
	if raw, _ := json.Marshal(must(t, s, "room_history", map[string]any{"room_id": dm.ID.String()})); !strings.Contains(string(raw), "they pass") {
		t.Fatalf("it was not kept: %s", raw)
	}
}
