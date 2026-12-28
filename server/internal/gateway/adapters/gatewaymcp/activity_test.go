package gatewaymcp_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/agentsession"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/live"
)

// silent announces to nobody.
type silent struct{}

func (silent) Announce(context.Context, live.Notice) error { return nil }

func TestAProgramTellsWhatItsAgentIsDoing(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	desk, id := r.desk(), identity.NewAgentSessionID().String()
	s := r.chat(desk, id)
	t.Cleanup(func() { _ = s.Close() })
	const working = `{"state":"working"}`
	if status, body := r.beside("/activity", http.MethodPost, desk, id, working); status != http.StatusNoContent {
		t.Fatalf("in no workspace: %d %s", status, body)
	}
	must(t, s, "attach_workspace", map[string]any{"handle": "laptop"})
	for name, tc := range map[string]struct {
		method, secret, chat, body string
		want                       int
	}{
		"nobody":         {http.MethodPost, "ahm_no", id, working, http.StatusUnauthorized},
		"no chat":        {http.MethodPost, desk, "", working, http.StatusBadRequest},
		"another method": {http.MethodGet, desk, id, "", http.StatusMethodNotAllowed},
		"not JSON":       {http.MethodPost, desk, id, "x", http.StatusBadRequest},
		"no such state":  {http.MethodPost, desk, id, `{"state":"dancing"}`, http.StatusBadRequest},
		"too long":       {http.MethodPost, desk, id, `{"state":"` + strings.Repeat("x", 2000) + `"}`, http.StatusBadRequest},
		"working":        {http.MethodPost, desk, id, working, http.StatusNoContent},
	} {
		if status, body := r.beside("/activity", tc.method, tc.secret, tc.chat, tc.body); status != tc.want {
			t.Errorf("%s: %d %s", name, status, body)
		}
	}
	there, err := r.sessions.List(ctx, r.tenant, r.owner)
	if err != nil || len(there) != 1 || there[0].State != agentsession.StateWorking {
		t.Fatalf("kept %+v %v", there, err)
	}
	r.team.left.Store(true)
	if status, body := r.beside("/activity", http.MethodPost, desk, id, working); status != http.StatusForbidden {
		t.Errorf("an owner who left: %d %s", status, body)
	}
}
