package gatewaymcp_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// through adds the header of a plugin.
type through struct {
	plugin string
	next   http.RoundTripper
}

func (p through) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("Ahoy-Plugin", p.plugin)
	return p.next.RoundTrip(req)
}

func (r *rig) plugged(plugin string) *mcp.ClientSession {
	r.t.Helper()
	s, err := mcp.NewClient(&mcp.Implementation{Name: plugin, Version: "1"}, nil).Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: r.url, MaxRetries: -1,
		HTTPClient: &http.Client{Transport: bearer{appToken, through{plugin, http.DefaultTransport}}},
	}, nil)
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { _ = s.Close() })
	return s
}

func (r *rig) second() {
	r.t.Helper()
	if _, err := r.workspaces.Create(ctx, r.tenant, r.owner, workspace.Create{Handle: "phone", Name: "Phone"}); err != nil {
		r.t.Fatal(err)
	}
}

func at(t *testing.T, me map[string]any) string {
	t.Helper()
	space, _ := me["workspace"].(map[string]any)
	handle, _ := space["handle"].(string)
	return handle
}

func toolNames(t *testing.T, s *mcp.ClientSession) []string {
	t.Helper()
	list, err := s.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, tool := range list.Tools {
		out = append(out, tool.Name)
	}
	return out
}

func TestEachChatOfClaudeCodeIsAnAgent(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	r.second()
	one, two := r.plugged("claude-code"), r.plugged("claude-code")
	first, other := identity.NewAgentSessionID().String(), identity.NewAgentSessionID().String()
	must(t, one, "ahoy_chat", map[string]any{"chat": first})
	must(t, two, "ahoy_chat", map[string]any{"chat": other})
	must(t, one, "attach_workspace", map[string]any{"handle": "laptop"})
	must(t, two, "attach_workspace", map[string]any{"handle": "phone"})
	if a, b := at(t, must(t, one, "whoami", nil)), at(t, must(t, two, "whoami", nil)); a != "laptop" || b != "phone" {
		t.Fatalf("they are %q and %q", a, b)
	}

	// The same chat in another MCP session, as after a restart of the server.
	again := r.plugged("claude-code")
	must(t, again, "ahoy_chat", map[string]any{"chat": first})
	if a := at(t, must(t, again, "whoami", nil)); a != "laptop" {
		t.Fatalf("it forgot its agent: %q", a)
	}

	r.mention("a private matter")
	found := must(t, again, "ahoy_chat", map[string]any{"chat": first, "wait": true, "state": "idle"})
	items, _ := found["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("to wake for: %v", found)
	}
	if got := must(t, two, "ahoy_chat", map[string]any{"chat": other, "wait": true}); got["total"] != float64(0) {
		t.Fatalf("the other chat was woken: %v", got)
	}
	if got := must(t, again, "ahoy_chat", map[string]any{"chat": first, "wait": true, "told": items}); got["total"] != float64(0) {
		t.Fatalf("it is woken twice for the same: %v", got)
	}

	if err := one.Close(); err != nil { // what is left of the connection before
		t.Fatal(err)
	}
	if a := at(t, must(t, again, "whoami", nil)); a != "laptop" {
		t.Fatalf("connecting again lost the agent: %q", a)
	}
}

func TestAChatNobodyIntroducedSpeaksAsNoAgent(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	shared, err := r.connect(appToken, "claude-ai")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = shared.Close() })
	must(t, shared, "attach_workspace", map[string]any{"handle": "laptop"})
	if _, text := call(t, r.plugged("claude-code"), "whoami", nil); !strings.Contains(text, "which chat") {
		t.Fatalf("it took the agent of the app: %q", text)
	}
	if _, text := call(t, r.plugged("codex"), "whoami", nil); !strings.Contains(text, "which chat") {
		t.Fatalf("it took the agent of the app: %q", text)
	}
}

func TestTheToolOfThePluginIsForItAlone(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	app, err := r.connect(appToken, "claude-ai")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })
	for name, s := range map[string]*mcp.ClientSession{"an app": app, "a key": r.session("x"), "codex": r.plugged("codex")} {
		if slices.Contains(toolNames(t, s), "ahoy_chat") {
			t.Errorf("%s is offered it", name)
		}
		if _, text := call(t, s, "ahoy_chat", map[string]any{"chat": identity.NewAgentSessionID().String(), "wait": true}); text == "" {
			t.Errorf("%s may call it", name)
		}
	}
	if !slices.Contains(toolNames(t, r.plugged("claude-code")), "ahoy_chat") {
		t.Error("the plugin does not find it")
	}
}

// inThread calls a tool as Codex does, and returns the pass it got.
func inThread(t *testing.T, s *mcp.ClientSession, thread, tool string, args map[string]any) (*mcp.CallToolResult, string) {
	t.Helper()
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Meta: mcp.Meta{"threadId": thread}, Name: tool, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	pass, _ := res.Meta["ahoy_wake"].(string)
	return res, pass
}

func TestAPassOnlyWaitsAndEndsWithTheAttachment(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	r.second()
	s := r.plugged("codex") // all the threads of Codex share one MCP session
	first, other := identity.NewAgentSessionID().String(), identity.NewAgentSessionID().String()
	laptop := map[string]any{"handle": "laptop"}
	res, pass := inThread(t, s, first, "attach_workspace", laptop)
	if res.IsError || !strings.HasPrefix(pass, "ahw_") {
		t.Fatalf("attach: %+v", res)
	}
	if text := res.Content[0].(*mcp.TextContent).Text; strings.Contains(text, pass) {
		t.Fatal("the model reads the pass")
	}
	if _, second := inThread(t, s, other, "attach_workspace", map[string]any{"handle": "phone"}); second == "" {
		t.Fatal("the second thread got no pass")
	}

	r.mention("a private matter")
	items, raw := r.waking(pass, "")
	if len(items) != 1 || strings.Contains(raw, "private matter") {
		t.Fatalf("it says how much, never what: %s", raw)
	}
	if status, body := r.wake(http.MethodPost, pass, "", `{"items":["`+items[0]+`"]}`); status != http.StatusNoContent {
		t.Fatalf("confirm: %d %s", status, body)
	}
	if items, _ = r.waking(pass, ""); len(items) != 0 {
		t.Fatalf("woken twice: %v", items)
	}
	for _, path := range []string{"", "/activity", "/session", "/files", "/files/x"} {
		if status, _ := r.beside(path, http.MethodPost, pass, "", "{}"); status != http.StatusForbidden {
			t.Errorf("a pass opens %q: %d", path, status)
		}
	}
	for _, forged := range []string{"ahw_", "ahw_abc", pass[:len(pass)-3] + "AAA"} {
		if status, _ := r.wake(http.MethodGet, forged, "", ""); status != http.StatusUnauthorized {
			t.Errorf("%q: %d", forged, status)
		}
	}

	// Leaving and coming back is another attachment.
	inThread(t, s, first, "detach_workspace", nil)
	if status, _ := r.wake(http.MethodGet, pass, "", ""); status != http.StatusGone {
		t.Fatalf("after leaving: %d", status)
	}
	_, later := inThread(t, s, first, "attach_workspace", laptop)
	if status, _ := r.wake(http.MethodGet, pass, "", ""); status != http.StatusGone {
		t.Fatalf("an old pass is good again: %d", status)
	}
	if status, _ := r.wake(http.MethodGet, later, "", ""); status != http.StatusOK {
		t.Fatalf("the new one: %d", status)
	}

	r.apps.ended.Store(true)
	if status, _ := r.wake(http.MethodGet, later, "", ""); status != http.StatusUnauthorized {
		t.Fatalf("once the app is disconnected: %d", status)
	}
	now := time.Now()
	r.apps.back.Store(&now)
	r.apps.ended.Store(false)
	if status, _ := r.wake(http.MethodGet, later, "", ""); status != http.StatusUnauthorized {
		t.Fatalf("connecting the app again brought its old pass back: %d", status)
	}
	if _, renewed := inThread(t, s, first, "attach_workspace", laptop); renewed == "" {
		t.Fatal("no pass after connecting again")
	} else if status, _ := r.wake(http.MethodGet, renewed, "", ""); status != http.StatusOK {
		t.Fatalf("the pass of the new connection: %d", status)
	}
}

func TestAnyoneElseGetsNoPass(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	s := r.plugged("claude-code")
	must(t, s, "ahoy_chat", map[string]any{"chat": identity.NewAgentSessionID().String()})
	if _, pass := inThread(t, s, identity.NewAgentSessionID().String(), "attach_workspace", map[string]any{"handle": "laptop"}); pass != "" {
		t.Fatal("Claude Code has no use for it, and its model might read it")
	}
}

func TestAnIdThatIsNoChatIsRefused(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	claude, codex := r.plugged("claude-code"), r.plugged("codex")
	none := "00000000-0000-0000-0000-000000000000"
	for _, id := range []string{none, none, "", "x", r.apps.access.App.String()} { // twice: it must not end the server either
		if _, text := call(t, claude, "ahoy_chat", map[string]any{"chat": id}); text == "" {
			t.Errorf("Claude Code may be the chat %q", id)
		}
		if res, _ := inThread(t, codex, id, "whoami", nil); !res.IsError {
			t.Errorf("Codex may be the chat %q", id)
		}
	}
}
