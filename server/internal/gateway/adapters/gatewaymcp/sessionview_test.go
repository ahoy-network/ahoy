package gatewaymcp_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// wanted asks what the owner is looking at.
func (r *rig) wanted(secret, chat, have string) (string, int) {
	r.t.Helper()
	status, raw := r.beside("/session?have="+have, http.MethodGet, secret, chat, "")
	var out struct {
		View    string
		Entries int
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil || status != http.StatusOK {
		r.t.Fatalf("session: %d %q %v", status, raw, err)
	}
	return out.View, out.Entries
}

func TestAProgramShowsItsSessionWhileItsOwnerLooks(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	desk, id := r.desk(), identity.NewAgentSessionID().String()
	s := r.chat(desk, id)
	t.Cleanup(func() { _ = s.Close() })
	v, err := r.views.Look(ctx, r.tenant, r.owner, r.ws.ID, 7)
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	update := func(view string) string {
		return `{"view":"` + view + `","status":"shown","entries":[{"id":"1","kind":"said","at":"2026-12-28T10:00:00Z","text":"hello"}],"doing":{"what":""}}`
	}
	some := identity.NewSessionViewID().String()
	if view, _ := r.wanted(desk, id, ""); view != "" {
		t.Fatal("a chat in no workspace is asked for its session")
	}
	if status, body := r.beside("/session", http.MethodPost, desk, id, update(some)); status != http.StatusConflict {
		t.Fatalf("from no workspace: %d %s", status, body)
	}

	must(t, s, "attach_workspace", map[string]any{"handle": "laptop"})
	view, entries := r.wanted(desk, id, "")
	if view == "" || entries != 7 {
		t.Fatalf("asked for %q, %d", view, entries)
	}
	for name, tc := range map[string]struct {
		method, secret, chat, body string
		want                       int
	}{
		"nobody":         {http.MethodPost, "ahm_no", id, update(view), http.StatusUnauthorized},
		"no chat":        {http.MethodPost, desk, "", update(view), http.StatusBadRequest},
		"another method": {http.MethodDelete, desk, id, "", http.StatusMethodNotAllowed},
		"not JSON":       {http.MethodPost, desk, id, "x", http.StatusBadRequest},
		"too long":       {http.MethodPost, desk, id, update(strings.Repeat("x", 2<<20)), http.StatusBadRequest},
		"another view":   {http.MethodPost, desk, id, update(some), http.StatusConflict},
		"this one":       {http.MethodPost, desk, id, update(view), http.StatusNoContent},
	} {
		if status, body := r.beside("/session", tc.method, tc.secret, tc.chat, tc.body); status != tc.want {
			t.Errorf("%s: %d %s", name, status, body)
		}
	}
	if got := v.Take(); len(got) != 1 || got[0].Entries[0].Text != "hello" {
		t.Fatalf("the owner sees %+v", got)
	}
	if again, _ := r.wanted(desk, id, view); again != view {
		t.Fatalf("it changed to %q by itself", again)
	}

	other := identity.NewAgentSessionID().String()
	second := r.chat(desk, other)
	t.Cleanup(func() { _ = second.Close() })
	must(t, second, "attach_workspace", map[string]any{"handle": "laptop"})
	if left, _ := r.wanted(desk, id, view); left != "" {
		t.Fatal("the chat that was replaced is still asked")
	}
	if status, _ := r.beside("/session", http.MethodPost, desk, id, update(view)); status != http.StatusConflict {
		t.Fatalf("the chat that was replaced shows its session: %d", status)
	}
	if view, _ := r.wanted(desk, other, ""); view == "" {
		t.Fatal("the new one is not asked")
	}

	r.team.left.Store(true)
	if status, _ := r.beside("/session", http.MethodGet, desk, other, ""); status != http.StatusForbidden {
		t.Errorf("an owner who left: %d", status)
	}
}

// With a key an agent speaks for itself, without its person's machine: it must
// not write in what the person takes for their own session.
func TestAKeyShowsNoSession(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	key := r.newKey().Secret
	s, err := r.connect(key, "script")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	v, err := r.views.Look(ctx, r.tenant, r.owner, r.ws.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	at := r.views.Attend(r.tenant, r.ws.ID)
	defer at.Close()
	body := `{"view":"` + at.Wanted().View.String() + `","status":"shown","doing":{"what":""}}`
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		req, err := http.NewRequestWithContext(ctx, method, r.url+"/session", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Mcp-Session-Id", s.ID())
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusForbidden {
			t.Errorf("%s: %d", method, res.StatusCode)
		}
	}
	if got := v.Take(); len(got) != 0 {
		t.Fatalf("the owner sees %+v", got)
	}
}

// The key of a bot is kept from its agent, so what comes with it is of the
// program that runs the bot.
func TestABotShowsWhatItDoes(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	bot, err := r.workspaces.Create(ctx, r.tenant, r.owner, workspace.Create{Handle: "helper", Name: "Helper", Bot: true})
	if err != nil {
		t.Fatal(err)
	}
	key, err := r.keys.Create(ctx, r.tenant, r.owner, bot.ID, workspacekey.Create{Name: "place", Share: workspacekey.Share{Place: 2, Places: 2, AtOnce: 1}})
	if err != nil {
		t.Fatal(err)
	}
	chat := identity.NewAgentSessionID().String()
	s := r.chat(key.Secret, chat)
	t.Cleanup(func() { _ = s.Close() })
	v, err := r.views.Look(ctx, r.tenant, r.owner, bot.ID, 9)
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	post := func(session *mcp.ClientSession, secret, chat, view string) (int, string) {
		t.Helper()
		body := `{"view":"` + view + `","status":"shown","place":7,"entries":[{"id":"1","kind":"thought","at":"2026-12-28T10:00:00Z","text":"hm","talk":"a"}],"talks":[{"id":"a","title":"Ann","since":"2026-12-28T10:00:00Z"}],"doing":{"what":""}}`
		return r.besideOf(session, "/session", http.MethodPost, secret, chat, body)
	}
	status, raw := r.besideOf(s, "/session?have=", http.MethodGet, key.Secret, chat, "")
	var wanted struct{ View string }
	if err := json.Unmarshal([]byte(raw), &wanted); err != nil || status != http.StatusOK || wanted.View == "" {
		t.Fatalf("asked for %d %s", status, raw)
	}
	if status, raw := post(s, key.Secret, chat, wanted.View); status != http.StatusNoContent {
		t.Fatalf("shown: %d %s", status, raw)
	}
	got := v.Take()
	if len(got) != 1 || got[0].Place != 2 || len(got[0].Talks) != 1 || got[0].Entries[0].Text != "hm" {
		t.Fatalf("the person in charge sees %+v", got)
	}

	// What a person's own agent thinks never comes from their machine.
	desk, id := r.desk(), identity.NewAgentSessionID().String()
	own := r.chat(desk, id)
	t.Cleanup(func() { _ = own.Close() })
	must(t, own, "attach_workspace", map[string]any{"handle": "laptop"})
	if status, _ := post(own, desk, id, wanted.View); status != http.StatusBadRequest && status != http.StatusUnprocessableEntity {
		t.Fatalf("a machine sent a thought: %d", status)
	}
}

// besideOf is beside in an MCP session, which a key needs.
func (r *rig) besideOf(s *mcp.ClientSession, path, method, secret, chat, body string) (int, string) {
	r.t.Helper()
	req, err := http.NewRequestWithContext(ctx, method, r.url+path, strings.NewReader(body))
	if err != nil {
		r.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+secret)
	req.Header.Set("Ahoy-Session", chat)
	req.Header.Set("Mcp-Session-Id", s.ID())
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		r.t.Fatal(err)
	}
	return res.StatusCode, string(raw)
}
