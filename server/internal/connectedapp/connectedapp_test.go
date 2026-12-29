package connectedapp_test

import (
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/connectedapp"
)

func TestNameOf(t *testing.T) {
	for client, want := range map[string]string{
		"https://claude.ai/oauth/mcp-oauth-client-metadata":   "Claude",
		"https://claude.ai/oauth/claude-code-client-metadata": "Claude Code",
		"https://chatgpt.com/oauth/client.json":               "ChatGPT",
		"https://chatgpt.com/oauth/codex/client.json":         "Codex",
		"https://claude.ai.evil.example/oauth/x":              "claude.ai.evil.example",
		"dcr_123":                                             "dcr_123",
	} {
		if got := connectedapp.NameOf(client); got != want {
			t.Errorf("%s: %q", client, got)
		}
	}
	if got := connectedapp.NameOf(strings.Repeat("x", 300)); len(got) != 80 {
		t.Errorf("%d characters", len(got))
	}
}

func TestOnlyASignInAfterDisconnectingCounts(t *testing.T) {
	at := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	a := connectedapp.App{}
	if !a.Allows(at) {
		t.Fatal("a connected app is allowed")
	}
	for range 2 {
		a = a.Disconnect(at)
		if a.Connected() || a.Allows(at.Add(-time.Hour)) || a.Allows(at.Add(2*time.Second)) || !a.Allows(at.Add(time.Minute)) {
			t.Fatal("only what was signed in to later counts")
		}
		a.DisconnectedAt = nil // connected again, from another device
		if a.Allows(at.Add(-time.Hour)) || !a.Allows(at.Add(time.Minute)) {
			t.Fatal("a sign-in from before comes back to life")
		}
		at = at.Add(time.Hour)
	}
}
