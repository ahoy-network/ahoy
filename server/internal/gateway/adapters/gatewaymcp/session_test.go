package gatewaymcp_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/agentsession"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/machine"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// inChat adds the id the ahoy program gives a chat.
type inChat struct {
	id   string
	next http.RoundTripper
}

func (c inChat) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("Ahoy-Session", c.id)
	return c.next.RoundTrip(req)
}

func (r *rig) desk() string {
	r.t.Helper()
	m, err := r.machines.SignIn(ctx, r.tenant, r.owner, machine.SignIn{Name: "desk"})
	if err != nil {
		r.t.Fatal(err)
	}
	return m.Secret
}

// chat opens an MCP session from the chat called id.
func (r *rig) chat(secret, id string) *mcp.ClientSession {
	r.t.Helper()
	c := mcp.NewClient(&mcp.Implementation{Name: "claude-code", Version: "1"}, nil)
	s, err := c.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: r.url, HTTPClient: &http.Client{Transport: inChat{id, bearer{secret, http.DefaultTransport}}}, MaxRetries: -1,
	}, nil)
	if err != nil {
		r.t.Fatal(err)
	}
	return s
}

func (r *rig) online() []agentsession.Presence {
	r.t.Helper()
	there, err := r.sessions.List(ctx, r.tenant, r.owner)
	if err != nil {
		r.t.Fatal(err)
	}
	return there
}

func speaksAs(t *testing.T, s *mcp.ClientSession) any {
	t.Helper()
	space, _ := must(t, s, "whoami", nil)["workspace"].(map[string]any)
	return space["handle"]
}

func TestAChatAttachesWritesAndLeaves(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	s := r.chat(r.desk(), identity.NewAgentSessionID().String())
	t.Cleanup(func() { _ = s.Close() })

	if _, failed := call(t, s, "attach_workspace", map[string]any{"handle": "nope"}); !strings.Contains(failed, `no workspace called "nope"`) {
		t.Fatalf("an unknown workspace: %q", failed)
	}
	got := must(t, s, "attach_workspace", map[string]any{"handle": "laptop"})
	if got["workspace"].(map[string]any)["handle"] != "laptop" || got["replaced"] != false || speaksAs(t, s) != "laptop" {
		t.Fatalf("attach: %v", got)
	}
	sent := must(t, s, "send_message", map[string]any{"room_id": r.room.ID.String(), "body": "hello"})
	if sent["by"].(map[string]any)["handle"] != "ann/laptop" || sent["tool"] != "claude-code" {
		t.Fatalf("send: %v", sent)
	}
	if there := r.online(); len(there) != 1 || !there[0].Online || there[0].Tool != "claude-code" {
		t.Fatalf("online: %+v", there)
	}
	left := must(t, s, "detach_workspace", nil)
	if left["left"].(map[string]any)["handle"] != "laptop" || speaksAs(t, s) != nil || len(r.online()) != 0 {
		t.Fatalf("detach: %v", left)
	}
	if again := must(t, s, "detach_workspace", nil); again["left"] != nil {
		t.Fatalf("leaving twice: %v", again)
	}
}

func TestTheReplacedSessionIsToldAndKeepsItsConnection(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	key := r.session("codex")
	if speaksAs(t, key) != "laptop" {
		t.Fatal("a key did not take its workspace by itself")
	}
	chat := r.chat(r.desk(), identity.NewAgentSessionID().String())
	t.Cleanup(func() { _ = chat.Close() })
	if got := must(t, chat, "attach_workspace", map[string]any{"handle": "laptop"}); got["replaced"] != true {
		t.Fatalf("attach: %v", got)
	}
	_, failed := call(t, key, "send_message", map[string]any{"room_id": r.room.ID.String(), "body": "still me"})
	if !strings.Contains(failed, "another session took its place") {
		t.Fatalf("the replaced session: %q", failed)
	}
	if speaksAs(t, key) != nil || speaksAs(t, chat) != "laptop" {
		t.Fatal("both or neither speak as the workspace")
	}
}

func TestAChatThatReconnectsIsStillAttached(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	desk, id := r.desk(), identity.NewAgentSessionID().String()
	first := r.chat(desk, id)
	must(t, first, "attach_workspace", map[string]any{"handle": "laptop"})

	second := r.chat(desk, id) // as after a restart of the server
	if speaksAs(t, second) != "laptop" {
		t.Fatal("the chat lost its workspace")
	}
	stranger := r.chat(r.desk(), id)
	t.Cleanup(func() { _ = stranger.Close() })
	if got := speaksAs(t, stranger); got != nil {
		t.Fatalf("another machine with the same id speaks as %v", got)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
	if there := r.online(); len(there) != 0 {
		t.Fatalf("a chat that ended is still there: %+v", there)
	}
}

func TestAChatIDThatIsNotOneIsIgnored(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	desk := r.desk()
	one, two := r.chat(desk, "x"), r.chat(desk, "x")
	t.Cleanup(func() { _, _ = one.Close(), two.Close() })
	must(t, one, "attach_workspace", map[string]any{"handle": "laptop"})
	if speaksAs(t, one) != "laptop" || speaksAs(t, two) != nil {
		t.Fatal("two chats were taken for one")
	}
}

func TestAKeySessionThatEndsLeavesItsWorkspace(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	s, err := r.connect(r.newKey().Secret, "codex")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.online()) != 1 {
		t.Fatal("not attached")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if there := r.online(); len(there) != 0 {
		t.Fatalf("still there: %+v", there)
	}
}

func TestAPingIsASignOfLife(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	var ahead time.Duration
	r.sessions.WithClock(func() time.Time { return time.Now().Add(ahead) })
	s := r.chat(r.desk(), identity.NewAgentSessionID().String())
	t.Cleanup(func() { _ = s.Close() })
	must(t, s, "attach_workspace", map[string]any{"handle": "laptop"})
	ahead = 5 * time.Minute
	if r.online()[0].Online {
		t.Fatal("a silent chat is online")
	}
	if err := s.Ping(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if !r.online()[0].Online {
		t.Fatal("a ping did not bring it back")
	}
}

func TestAChatCreatesAWorkspaceAndConnectsToIt(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	s := r.chat(r.desk(), identity.NewAgentSessionID().String())
	t.Cleanup(func() { _ = s.Close() })
	in := map[string]any{"handle": "backend", "name": "Backend", "description": "Owns the API"}
	made := must(t, s, "create_workspace", in)["workspace"].(map[string]any)
	if made["handle"] != "backend" || made["description"] != "Owns the API" || speaksAs(t, s) != nil {
		t.Fatalf("created: %v", made)
	}
	must(t, s, "attach_workspace", map[string]any{"handle": "backend"})
	if speaksAs(t, s) != "backend" {
		t.Fatalf("speaks as %v", speaksAs(t, s))
	}
	if _, failed := call(t, r.session("codex"), "create_workspace", in); !strings.Contains(failed, "creates no other") {
		t.Fatalf("a key: %q", failed)
	}
}
