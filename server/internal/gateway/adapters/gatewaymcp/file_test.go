package gatewaymcp_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/draft"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// A program uploads beside the protocol, the agent sends the id, and its owner
// approves before anyone may download it.
func TestAProgramUploadsAndDownloadsFiles(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	desk, id := r.desk(), identity.NewAgentSessionID().String()
	s := r.chat(desk, id)
	t.Cleanup(func() { _ = s.Close() })
	const plan = `{"name":"../plan.pdf","size":8}`
	if status, body := r.beside("/files", http.MethodPost, desk, id, plan); status != http.StatusUnprocessableEntity || !strings.Contains(body, "attach_workspace") {
		t.Fatalf("in no workspace: %d %s", status, body)
	}
	must(t, s, "attach_workspace", map[string]any{"handle": "laptop"})
	for name, tc := range map[string]struct {
		method, path, secret, chat, body string
		want                             int
	}{
		"nobody":              {http.MethodPost, "", "ahm_no", id, plan, http.StatusUnauthorized},
		"no chat":             {http.MethodPost, "", desk, "", plan, http.StatusBadRequest},
		"another method":      {http.MethodGet, "", desk, id, "", http.StatusMethodNotAllowed},
		"not JSON":            {http.MethodPost, "", desk, id, "x", http.StatusBadRequest},
		"too large":           {http.MethodPost, "", desk, id, `{"name":"a","size":99999999999}`, http.StatusBadRequest},
		"no such file":        {http.MethodPut, "/nope?offset=0", desk, id, "x", http.StatusNotFound},
		"without offset":      {http.MethodPut, "/" + identity.NewFileID().String(), desk, id, "x", http.StatusBadRequest},
		"part of a stranger":  {http.MethodPut, "/" + identity.NewFileID().String() + "?offset=0", desk, id, "x", http.StatusNotFound},
		"a part too large":    {http.MethodPut, "/" + identity.NewFileID().String() + "?offset=0", desk, id, strings.Repeat("x", file.PartBytes+1), http.StatusBadRequest},
		"what is not there":   {http.MethodGet, "/" + identity.NewFileID().String() + "?offset=0", desk, id, "", http.StatusNotFound},
		"deleting is not for": {http.MethodDelete, "/" + identity.NewFileID().String() + "?offset=0", desk, id, "", http.StatusMethodNotAllowed},
	} {
		if status, body := r.beside("/files"+tc.path, tc.method, tc.secret, tc.chat, tc.body); status != tc.want {
			t.Errorf("%s: %d %s", name, status, body)
		}
	}

	status, body := r.beside("/files", http.MethodPost, desk, id, plan)
	var up struct {
		ID    string `json:"id"`
		Ready bool   `json:"ready"`
	}
	if err := json.Unmarshal([]byte(body), &up); status != http.StatusOK || err != nil {
		t.Fatalf("start: %d %s", status, body)
	}
	for _, part := range []struct{ at, text string }{{"0", "the "}, {"4", "plan"}} {
		if status, body = r.beside("/files/"+up.ID+"?offset="+part.at, http.MethodPut, desk, id, part.text); status != http.StatusOK {
			t.Fatalf("part: %d %s", status, body)
		}
	}
	if err := json.Unmarshal([]byte(body), &up); err != nil || !up.Ready {
		t.Fatalf("complete: %s", body)
	}

	if _, err := r.rooms.AddPerson(ctx, r.tenant, r.owner, r.room.ID, room.AddPerson{User: r.other, Role: room.RoleMember}); err != nil {
		t.Fatal(err)
	}
	if _, failed := call(t, s, "send_message", map[string]any{"room_id": r.room.ID.String(), "files": []string{"nope"}}); !strings.Contains(failed, "upload_file") {
		t.Fatalf("a bad id: %q", failed)
	}
	sent := must(t, s, "send_message", map[string]any{"room_id": r.room.ID.String(), "files": []string{up.ID}})
	if sent["waits_for_owner"] != true || sent["files"].([]any)[0].(map[string]any)["name"] != "plan.pdf" {
		t.Fatalf("it waits for its owner: %v", sent)
	}
	if status, _ := r.beside("/files/"+up.ID+"?offset=0", http.MethodGet, desk, id, ""); status != http.StatusNotFound {
		t.Fatalf("no message has it: %d", status)
	}
	open, err := r.drafts.List(ctx, r.tenant, r.owner, query.Pagination{})
	if err != nil || len(open.Items) != 1 {
		t.Fatalf("waiting: %v %+v", err, open)
	}
	if _, err := r.drafts.Send(ctx, r.tenant, r.owner, open.Items[0].ID, draft.Send{}); err != nil {
		t.Fatal(err)
	}
	history := must(t, s, "room_history", map[string]any{"room_id": r.room.ID.String()})
	got := history["messages"].([]any)[0].(map[string]any)["files"].([]any)[0].(map[string]any)
	if got["id"] != up.ID || got["size"] != float64(8) {
		t.Fatalf("in the history: %v", got)
	}
	for at, want := range map[string]string{"0": "the plan", "4": "plan", "8": "", "99": ""} {
		if status, body := r.beside("/files/"+up.ID+"?offset="+at, http.MethodGet, desk, id, ""); status != http.StatusOK || body != want {
			t.Fatalf("from %s: %d %q", at, status, body)
		}
	}
	r.team.left.Store(true)
	if status, _ := r.beside("/files/"+up.ID+"?offset=0", http.MethodGet, desk, id, ""); status != http.StatusForbidden {
		t.Fatalf("an owner who left: %d", status)
	}
}
