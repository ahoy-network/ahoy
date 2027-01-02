package gatewaymcp_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/botturn"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey"
)

func TestABotHearsWhoseTurnItIs(t *testing.T) {
	r := newRig(t, 30*time.Second, 0)
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	bot, err := r.workspaces.Create(ctx, r.tenant, r.owner, workspace.Create{Handle: "browser", Name: "Browser", Bot: true})
	ok(err)
	r.packs.turns(bot.ID)
	k, err := r.keys.Create(ctx, r.tenant, r.owner, bot.ID, workspacekey.Create{Name: "bot"})
	ok(err)
	chat := identity.NewAgentSessionID().String()
	s := r.chat(k.Secret, chat)
	t.Cleanup(func() { _ = s.Close() })
	get := func(query string) (int, string) {
		t.Helper()
		return r.besideOf(s, "/turn?"+query, http.MethodGet, k.Secret, chat, "")
	}
	put := func(body string) int {
		t.Helper()
		status, _ := r.besideOf(s, "/turn", http.MethodPut, k.Secret, chat, body)
		return status
	}
	if status, raw := get("run=a"); status != http.StatusOK || !strings.Contains(raw, `"state":"bot"`) || !strings.Contains(raw, `"bot_can_ask":true`) {
		t.Fatalf("%d %s", status, raw)
	}
	if status, _ := get(""); status != http.StatusBadRequest {
		t.Errorf("without its run: %d", status)
	}
	if status := put(`{"do":"stopped","run":"a"}`); status != http.StatusConflict {
		t.Errorf("nobody asked for it: %d", status)
	}
	_, err = r.turns.Take(ctx, r.tenant, r.owner, bot.ID, 1)
	ok(err)
	if _, raw := get("run=a"); !strings.Contains(raw, `"state":"stopping"`) {
		t.Errorf("it is told %s", raw)
	}
	if status := put(`{"do":"stopped","run":"a"}`); status != http.StatusNoContent {
		t.Errorf("it stopped: %d", status)
	}
	now, err := r.turns.Of(ctx, r.tenant, r.owner, bot.ID)
	if ok(err); now[0].State != botturn.StateTaken {
		t.Errorf("the person has %+v", now)
	}
	if _, raw := get("run=b"); !strings.Contains(raw, `"ended":"restarted"`) {
		t.Errorf("another run of the bot is told %s", raw)
	}

	dm, err := r.rooms.OpenDM(ctx, r.tenant, r.owner, room.OpenDM{Workspace: bot.ID})
	ok(err)
	said, err := r.messages.Post(ctx, r.tenant, room.Participant{User: r.owner}, dm.ID, message.Post{Body: "pay"})
	ok(err)
	ask := func(message, thread string) int {
		return put(fmt.Sprintf(`{"do":"ask","room_id":%q,"message_id":%q,"thread_id":%q,"text":"Sign in"}`, dm.ID, message, thread))
	}
	if status := ask(identity.NewMessageID().String(), ""); status != http.StatusNotFound {
		t.Errorf("about a message that is not there: %d", status)
	}
	if status := ask(said.ID.String(), identity.NewMessageID().String()); status != http.StatusBadRequest {
		t.Errorf("in a thread of another message: %d", status)
	}
	if status := ask(said.ID.String(), ""); status != http.StatusNoContent {
		t.Fatalf("it cannot ask: %d", status)
	}
	asked, err := r.turns.Asked(ctx, r.tenant, r.owner)
	if ok(err); len(asked) != 1 || asked[0].Text != "Sign in" || asked[0].Message != said.ID {
		t.Fatalf("its person sees %+v", asked)
	}
	ok(r.turns.Reply(ctx, r.tenant, r.owner, asked[0].ID, botturn.Reply{Done: true, Note: "It wanted a code"}))
	if _, raw := get("run=b"); !strings.Contains(raw, `"answer":"done"`) || !strings.Contains(raw, "It wanted a code") {
		t.Errorf("it is told %s", raw)
	}
	heard := fmt.Sprintf(`{"do":"heard","id":%q}`, asked[0].ID)
	for i, want := range []int{http.StatusNoContent, http.StatusNotFound} {
		if status := put(heard); status != want {
			t.Errorf("%d, heard: %d", i, status)
		}
	}
	if status := put(`{"do":"take"}`); status != http.StatusBadRequest {
		t.Errorf("a bot takes nothing: %d", status)
	}
	if status, _ := r.besideOf(s, "/turn?run=a", http.MethodGet, r.newKey().Secret, chat, ""); status != http.StatusForbidden {
		t.Errorf("an agent of a person: %d", status)
	}
}
