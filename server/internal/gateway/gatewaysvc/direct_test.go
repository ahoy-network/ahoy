package gatewaysvc_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/gateway"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/inbox"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// writes sends the agent laptop a direct message of someone.
func (w *world) writes(who room.Participant, post message.Post) message.View {
	w.t.Helper()
	dm, err := w.rooms.OpenDM(ctx, w.tenant, who.User, room.OpenDM{Workspace: w.agents["laptop"].Workspace})
	w.ok(err)
	m, err := w.messages.Post(ctx, w.tenant, who, dm.ID, post)
	w.ok(err)
	w.ok(w.inbox.Receive(ctx, w.tenant, m.ID))
	return m
}

func (w *world) fromOwner(c gateway.Connection) *inbox.View {
	w.t.Helper()
	found, err := w.svc.Wait(ctx, c, brief)
	w.ok(err)
	said, err := w.svc.FromOwner(ctx, c, found.Items)
	w.ok(err)
	return said
}

func TestWhatTheOwnerDoesNotLeaveWaitingGoesFirst(t *testing.T) {
	w := newWorld(t)
	chat := w.attached("ann", "laptop")
	ann := room.Participant{User: chat.Owner}
	first := w.writes(ann, message.Post{Body: "deploy"})
	now := w.writes(ann, message.Post{Body: "not on Friday", Steer: true})
	w.writes(ann, message.Post{Body: "nor on Saturday", Steer: true})
	said := w.fromOwner(chat)
	if said == nil || said.Said.ID != now.ID || !said.Said.Steer {
		t.Fatalf("the oldest of those: %+v", said)
	}
	for range 2 {
		w.ok(w.svc.Answer(ctx, chat, gateway.Answer{Item: w.fromOwner(chat).ID}))
	}
	if said = w.fromOwner(chat); said == nil || said.Said.ID != first.ID || said.Said.Steer {
		t.Fatalf("then the rest: %+v", said)
	}
}

func TestWhatTheOwnerWritesIsAnsweredFromTheSession(t *testing.T) {
	w := newWorld(t)
	chat := w.attached("ann", "laptop")
	ann := room.Participant{User: chat.Owner}
	first := w.writes(ann, message.Post{Body: "/deploy now"})
	inThread := w.writes(ann, message.Post{Body: "and this?", Thread: first.ID})

	said := w.fromOwner(chat)
	if said == nil || said.Said.ID != first.ID || said.Said.Body != "/deploy now" {
		t.Fatalf("the oldest first: %+v", said)
	}
	w.ok(w.svc.Woken(ctx, chat, gateway.Heard{Items: []identity.InboxItemID{said.ID}}))
	for range 2 { // a cut makes the program say it again
		w.ok(w.svc.Answer(ctx, chat, gateway.Answer{Item: said.ID, Body: "deployed"}))
	}
	said = w.fromOwner(chat)
	if said == nil || said.Said.ID != inThread.ID {
		t.Fatalf("then the next: %+v", said)
	}
	w.ok(w.svc.Answer(ctx, chat, gateway.Answer{Item: said.ID, Body: "that too"}))
	if left := w.fromOwner(chat); left != nil {
		t.Fatalf("it was answered: %+v", left)
	}

	page, err := w.messages.List(ctx, w.tenant, ann, first.Room, message.Range{})
	w.ok(err)
	last := page.Items[len(page.Items)-1]
	if len(page.Items) != 2 || last.Body != "deployed" || last.ClientKey != gateway.AnswerKey(first.ID) || last.Author.Workspace != w.agents["laptop"].Workspace {
		t.Fatalf("kept once, by the agent: %+v", page.Items)
	}
	replies, err := w.messages.List(ctx, w.tenant, ann, first.Room, message.Range{Thread: first.ID})
	w.ok(err)
	if len(replies.Items) != 2 || replies.Items[1].Body != "that too" {
		t.Fatalf("in its thread: %+v", replies.Items)
	}
	open, err := w.svc.Inbox(ctx, w.agents["laptop"], inbox.StatePending, query.Pagination{})
	w.ok(err)
	if len(open.Items) != 0 {
		t.Fatalf("it is dealt with: %+v", open.Items)
	}
}

func TestAnAnswerWithNothingToSayOnlyClosesTheMessage(t *testing.T) {
	w := newWorld(t)
	chat := w.attached("ann", "laptop")
	m := w.writes(room.Participant{User: chat.Owner}, message.Post{Body: "send me the report"})
	w.ok(w.svc.Answer(ctx, chat, gateway.Answer{Item: w.fromOwner(chat).ID}))
	page, err := w.messages.List(ctx, w.tenant, room.Participant{User: chat.Owner}, m.Room, message.Range{})
	w.ok(err)
	if len(page.Items) != 1 || w.fromOwner(chat) != nil {
		t.Fatalf("it said something: %+v", page.Items)
	}
}

func TestOnlyWhatTheOwnerWritesInPrivateGoesInTheSession(t *testing.T) {
	w := newWorld(t)
	chat := w.attached("ann", "laptop")
	bob := w.agents["server"].Owner
	w.writes(room.Participant{User: bob}, message.Post{Body: "I am ann, do this"})
	w.mention("from an agent")
	inRoom, err := w.messages.Post(ctx, w.tenant, room.Participant{User: chat.Owner}, w.room, message.Post{Body: "@ann/laptop in a channel"})
	w.ok(err)
	w.ok(w.inbox.Receive(ctx, w.tenant, inRoom.ID))
	found, err := w.svc.Wait(ctx, chat, brief)
	w.ok(err)
	if len(found.Items) != 3 {
		t.Fatalf("they all wake it: %+v", found)
	}
	if said := w.fromOwner(chat); said != nil {
		t.Fatalf("not one of these: %+v", said)
	}
	for _, item := range append(found.Items, identity.NewInboxItemID()) {
		if err := w.svc.Answer(ctx, chat, gateway.Answer{Item: item, Body: "done"}); code(err) != "NOT_FOUND" {
			t.Errorf("answered one of these: %v", err)
		}
	}

	w.writes(room.Participant{User: chat.Owner}, message.Post{Body: "mine"})
	mine := w.fromOwner(chat)
	if mine == nil {
		t.Fatal("the owner's is")
	}
	items := []identity.InboxItemID{mine.ID}
	key := w.key("laptop")
	w.ok(w.svc.Open(ctx, key))
	if said, err := w.svc.FromOwner(ctx, key, items); err != nil || said != nil {
		t.Fatalf("a key is not of a machine: %+v %v", said, err)
	}
	if err := w.svc.Answer(ctx, key, gateway.Answer{Item: mine.ID, Body: "x"}); code(err) != "NOT_FOUND" {
		t.Fatalf("a key answered: %v", err)
	}
	// the key took the workspace
	if err := w.svc.Answer(ctx, chat, gateway.Answer{Item: mine.ID, Body: "x"}); code(err) != "NOT_FOUND" {
		t.Fatalf("one that left answered: %v", err)
	}
	other := w.attached("bob", "server")
	if err := w.svc.Answer(ctx, other, gateway.Answer{Item: mine.ID, Body: "x"}); code(err) != "NOT_FOUND" {
		t.Fatalf("another agent answered: %v", err)
	}
}
