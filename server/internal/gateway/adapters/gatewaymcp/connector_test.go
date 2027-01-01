package gatewaymcp_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The program of a bot says in which room it is, apart from what its model asks.
func TestABotIsHeldToTheRoomItsProgramSays(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	w, err := r.workspaces.Create(ctx, r.tenant, r.owner, workspace.Create{Handle: "helper", Name: "Helper", Bot: true})
	if err != nil {
		t.Fatal(err)
	}
	k, err := r.keys.Create(ctx, r.tenant, r.owner, w.ID, workspacekey.Create{Name: "test"})
	if err != nil {
		t.Fatal(err)
	}
	s, err := r.connect(k.Secret, "ahoy")
	if err != nil {
		t.Fatal(err)
	}
	read := func(meta mcp.Meta) string {
		t.Helper()
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Meta: meta, Name: "room_history", Arguments: map[string]any{"room_id": r.room.ID.String()}})
		if err != nil {
			t.Fatal(err)
		}
		return res.Content[0].(*mcp.TextContent).Text
	}
	for room, refused := range map[string]bool{"": true, identity.NewRoomID().String(): true, r.room.ID.String(): false} {
		if got := read(mcp.Meta{"ahoy/room": room}); strings.Contains(got, "the person in charge of you lets you") != refused {
			t.Errorf("in %q: %s", room, got)
		}
	}
	if got := read(mcp.Meta{"ahoy/room": "x"}); !strings.Contains(got, "ahoy/room has the id of a room") {
		t.Errorf("got %s", got)
	}
}

func TestTheToolsOfAConnectorAreOnlyOfItsAgents(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	made, err := r.notices.Create(ctx, r.tenant, r.owner, r.room.ID, notice.Create{Name: "WhatsApp", Kind: notice.KindApp})
	ok(err)
	ana, err := r.notices.Say(ctx, made.Source, notice.Incoming{ID: "1", Thread: "519", From: "Ana", FromID: "519", Text: "hi"})
	ok(err)
	s := r.session("claude-code")
	list := func(meta mcp.Meta) map[string]*mcp.Tool {
		t.Helper()
		got, err := s.ListTools(ctx, &mcp.ListToolsParams{Meta: meta})
		ok(err)
		out := map[string]*mcp.Tool{}
		for _, x := range got.Tools {
			out[x.Name] = x
		}
		return out
	}
	use := func(meta mcp.Meta, args map[string]any) (string, bool) {
		t.Helper()
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Meta: meta, Name: "whatsapp_reply", Arguments: args})
		ok(err)
		return res.Content[0].(*mcp.TextContent).Text, !res.IsError
	}
	here := mcp.Meta{"ahoy/messages": []any{ana.String()}}
	give := func(grants notice.Grants) {
		ok(r.notices.LinkAgent(ctx, r.tenant, r.owner, r.room.ID, made.Source.ID, r.ws.ID, grants))
	}

	give(nil)
	if list(nil)["whatsapp_reply"] != nil {
		t.Error("it only hears")
	}
	if text, done := use(here, map[string]any{"text": "hi"}); done || !strings.Contains(text, "not found") {
		t.Errorf("by its name: %s", text)
	}
	give(notice.Grants{"reply": notice.GrantFree})
	tool := list(nil)["whatsapp_reply"]
	if tool == nil || tool.Meta["ahoy/replies"] != true || tool.Meta["ahoy/connector"] != "WhatsApp" {
		t.Fatalf("got %+v", tool)
	}
	schema, _ := tool.InputSchema.(map[string]any)
	if required, _ := schema["required"].([]any); !slices.Contains(required, any("message_id")) {
		t.Errorf("a person's program says which message: %v", schema)
	}
	if tool = list(here)["whatsapp_reply"]; tool == nil {
		t.Fatal("it is not there for the bot")
	} else if properties, _ := tool.InputSchema.(map[string]any)["properties"].(map[string]any); properties["message_id"] != nil {
		t.Error("the model of a bot does not choose the message")
	}
	if list(mcp.Meta{"ahoy/messages": []any{}})["whatsapp_reply"] != nil {
		t.Error("it is about no message")
	}
	if text, done := use(here, map[string]any{"text": "size 38"}); !done || !strings.Contains(text, `"sent_outside":"waiting"`) {
		t.Errorf("got %s", text)
	}
	if text, done := use(nil, map[string]any{"text": "size 39", "message_id": ana.String()}); !done || !strings.Contains(text, `"size 39"`) {
		t.Errorf("got %s", text)
	}
	if text, done := use(nil, map[string]any{"text": "to whom?"}); done {
		t.Errorf("got %s", text)
	}
}
