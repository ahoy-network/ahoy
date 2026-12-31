package gatewaysvc_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/gateway"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/inbox"
	"github.com/ahoy-network/ahoy/server/internal/live"
	"github.com/ahoy-network/ahoy/server/internal/live/livesvc"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teamfake"
)

// nobody announces to other replicas.
type nobody struct{}

func (nobody) Announce(context.Context, live.Notice) error { return nil }

func newLive(rooms room.Queries) *livesvc.Service {
	return livesvc.New(nobody{}, rooms, teamfake.Guests{}, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

const (
	long  = 10 * time.Second // never reached unless the test fails
	brief = 20 * time.Millisecond
)

type answer struct {
	found gateway.Waking
	err   error
}

// waits starts waiting for what has to wake a session.
func (w *world) waits(c gateway.Connection) chan answer {
	got := make(chan answer, 1)
	go func() {
		found, err := w.svc.Wait(ctx, c, long)
		got <- answer{found, err}
	}()
	return got
}

// mention sends the agent laptop a message from bob's, and tells its owner.
func (w *world) mention(body string) {
	w.t.Helper()
	m := w.send("server", "@ann/laptop "+body)
	w.ok(w.inbox.Receive(ctx, w.tenant, m.ID))
	w.live.Deliver(ctx, live.Notice{Tenant: w.tenant, Topic: live.TopicInbox, Users: []identity.UserID{w.agents["laptop"].Owner}})
}

func (w *world) attached(who, handle string) gateway.Connection {
	w.t.Helper()
	chat := w.account(who)
	_, err := w.svc.Attach(ctx, chat, gateway.Pick{Handle: handle})
	w.ok(err)
	return chat
}

// expectWaking checks how much there is to wake a session for right now.
func (w *world) expectWaking(c gateway.Connection, want int) []identity.InboxItemID {
	w.t.Helper()
	found, err := w.svc.Wait(ctx, c, brief)
	w.ok(err)
	if found.Total != want || len(found.Items) != want {
		w.t.Fatalf("waking %+v, want %d", found, want)
	}
	return found.Items
}

func TestAWaitEndsWhenThereIsSomething(t *testing.T) {
	w := newWorld(t)
	chat := w.attached("ann", "laptop")
	w.expectWaking(chat, 0)

	waiting := w.waits(chat)
	w.mention("one")
	if got := <-waiting; got.err != nil || got.found.Total != 1 {
		t.Fatalf("while it waited: %+v", got)
	}
	w.mention("two")
	both := w.expectWaking(chat, 2) // until it is confirmed it is said again

	w.ok(w.svc.Woken(ctx, chat, gateway.Heard{Items: both}))
	w.expectWaking(chat, 0)
	page, err := w.svc.Inbox(ctx, w.agents["laptop"], inbox.StatePending, query.Pagination{})
	w.ok(err)
	if len(page.Items) != 2 {
		t.Fatalf("the agent has yet to deal with them: %+v", page.Items)
	}
}

func TestOnlyTheAttachedSessionIsWoken(t *testing.T) {
	w := newWorld(t)
	w.mention("hi")
	first := w.attached("ann", "laptop")
	items := w.expectWaking(first, 1)

	second := w.attached("ann", "laptop")
	w.expectWaking(first, 0)
	w.ok(w.svc.Woken(ctx, first, gateway.Heard{Items: items})) // it no longer speaks for the workspace
	w.expectWaking(second, 1)
	w.expectWaking(w.attached("bob", "server"), 0)
}

func TestASessionHearsWhenItIsAttached(t *testing.T) {
	w := newWorld(t)
	w.mention("hi")
	chat := w.account("ann")
	waiting := w.waits(chat)
	_, err := w.svc.Attach(ctx, chat, gateway.Pick{Handle: "laptop"})
	w.ok(err)
	w.live.Deliver(ctx, live.Notice{Tenant: w.tenant, Topic: live.TopicAgents, Users: []identity.UserID{chat.Owner}})
	if got := <-waiting; got.err != nil || got.found.Total != 1 {
		t.Fatalf("after attaching: %+v", got)
	}
}

func TestAnOwnerWhoLeftIsNotWoken(t *testing.T) {
	w := newWorld(t)
	chat := w.attached("ann", "laptop")
	w.mention("hi")
	items := w.expectWaking(chat, 1)
	w.team.set(chat.Owner, team.Standing{})
	if _, err := w.svc.Wait(ctx, chat, brief); code(err) != "FORBIDDEN" {
		t.Fatalf("wait: %v", err)
	}
	if err := w.svc.Woken(ctx, chat, gateway.Heard{Items: items}); code(err) != "FORBIDDEN" {
		t.Fatalf("confirm: %v", err)
	}
}

func TestAWaitEndsWithTheServerAndWithTheCaller(t *testing.T) {
	w := newWorld(t)
	chat := w.attached("ann", "laptop")
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := w.svc.Wait(gone, chat, long); err == nil {
		t.Fatal("it outlived its caller")
	}
	waiting := w.waits(chat)
	w.live.Stop()
	if got := <-waiting; got.err != nil || got.found.Total != 0 {
		t.Fatalf("while stopping: %+v", got)
	}
}
