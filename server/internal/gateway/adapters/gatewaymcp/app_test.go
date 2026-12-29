package gatewaymcp_test

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/connectedapp"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

const appToken = "eyJ.app.token"

// fakeApps lets in one token until it is ended.
type fakeApps struct {
	connectedapp.Commands
	access connectedapp.Access
	ended  atomic.Bool
	back   atomic.Pointer[time.Time] // when it was connected again
}

func (f *fakeApps) Authenticate(_ context.Context, token string) (connectedapp.Access, error) {
	if token == "unreachable" {
		return connectedapp.Access{}, errx.External("iamkit does not answer")
	}
	if token != appToken || f.ended.Load() {
		return connectedapp.Access{}, connectedapp.ErrNotConnected()
	}
	return f.access, nil
}

// Held lets passes through until the app was ended, and none of before again.
func (f *fakeApps) Held(_ context.Context, _ identity.TenantID, _ identity.UserID, app identity.ConnectedAppID, since time.Time) error {
	if at := f.back.Load(); f.ended.Load() || app != f.access.App || at != nil && at.After(since) {
		return connectedapp.ErrNotConnected()
	}
	return nil
}

func (r *rig) post(path, authorization string) *http.Response {
	r.t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.url+path, strings.NewReader(`{}`))
	if err != nil {
		r.t.Fatal(err)
	}
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	_ = res.Body.Close()
	return res
}

func TestOnlyAnAppIsToldWhereToSignIn(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	revoked := r.newKey()
	if _, err := r.keys.Revoke(ctx, r.tenant, r.owner, r.ws.ID, revoked.Key.ID); err != nil {
		t.Fatal(err)
	}
	for authorization, told := range map[string]bool{
		"": true, "Bearer eyJ.other": true, "Basic abc": true,
		"Bearer " + revoked.Secret: false, "bearer  ahm_x": false, "Bearer ahk_x": false,
	} {
		res := r.post("", authorization)
		challenge := res.Header.Get("WWW-Authenticate")
		if res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%q: %d", authorization, res.StatusCode)
		}
		if got := strings.Contains(challenge, `resource_metadata="https://ahoy.test/.well-known/oauth-protected-resource/mcp"`) &&
			strings.Contains(challenge, `scope="ahoy-mcp:connect"`); got != told {
			t.Errorf("%q: %q", authorization, challenge)
		}
	}
	if res := r.post("", "Bearer unreachable"); res.StatusCode != http.StatusInternalServerError {
		t.Errorf("a token nobody could check is not a wrong one: %d", res.StatusCode)
	}
}

func TestAnAppOnlyReachesTheProtocol(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	for _, path := range []string{"/wake", "/activity", "/session", "/files", "/files/x"} {
		if res := r.post(path, "Bearer "+appToken); res.StatusCode != http.StatusForbidden {
			t.Errorf("%s: %d", path, res.StatusCode)
		}
	}
}

func TestTheChatsOfAnAppSpeakAsTheSameAgent(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	first, err := r.connect(appToken, "claude-ai")
	if err != nil {
		t.Fatal(err)
	}
	me, _ := call(t, first, "whoami", nil)
	if me["app"] != "Claude" || me["workspace"] != nil || me["key"] != nil || me["machine"] != nil {
		t.Fatalf("before attaching: %v", me)
	}
	if _, text := call(t, first, "attach_workspace", map[string]any{"handle": "laptop"}); text != "" {
		t.Fatal(text)
	}
	if err := first.Close(); err != nil { // the chat ends; the connection does not
		t.Fatal(err)
	}

	second, err := r.connect(appToken, "claude-ai")
	if err != nil {
		t.Fatal(err)
	}
	third, err := r.connect(appToken, "claude-ai")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = second.Close(), third.Close() })
	for _, chat := range []map[string]any{first2(call(t, second, "whoami", nil)), first2(call(t, third, "whoami", nil))} {
		if at, _ := chat["workspace"].(map[string]any); at["handle"] != "laptop" {
			t.Fatalf("it forgot the agent: %v", chat)
		}
	}

	// Another session takes the place, and the app does not take it back alone.
	desk := r.session("codex")
	if me, _ := call(t, desk, "whoami", nil); me["workspace"] == nil {
		t.Fatalf("the key attaches by itself: %v", me)
	}
	if me, _ := call(t, second, "whoami", nil); me["workspace"] != nil {
		t.Fatalf("the app went back by itself: %v", me)
	}

	r.apps.ended.Store(true)
	if res := r.post("", "Bearer "+appToken); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("once disconnected: %d", res.StatusCode)
	}
}

func TestAnAppCreatesWorkspacesLikeItsPerson(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	s, err := r.connect(appToken, "claude-ai")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if _, text := call(t, s, "create_workspace", map[string]any{"handle": "claude", "name": "Claude"}); text != "" {
		t.Fatal(text)
	}
	var made workspace.Workspace
	if made, err = r.workspaces.GetByHandle(ctx, r.tenant, r.owner, "claude"); err != nil || made.Owner != r.owner {
		t.Fatalf("%+v %v", made, err)
	}
	r.team.left.Store(true)
	if _, text := call(t, s, "create_workspace", map[string]any{"handle": "late", "name": "Late"}); text == "" {
		t.Fatal("whoever is not in the team creates nothing")
	}
}

func first2(out map[string]any, _ string) map[string]any { return out }
