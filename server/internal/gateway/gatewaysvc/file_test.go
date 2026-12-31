package gatewaysvc_test

import (
	"io"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/draft"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/gateway"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

func (w *world) upload(a gateway.Agent, name string) identity.FileID {
	w.t.Helper()
	f, err := w.svc.StartFile(ctx, a, file.Upload{Name: name, Size: 3})
	w.ok(err)
	_, err = w.svc.AppendFile(ctx, a, f.ID, file.Part{Data: []byte("abc")})
	w.ok(err)
	return f.ID
}

func (w *world) allow(rule file.AgentRule) {
	w.t.Helper()
	p := file.DefaultPolicy()
	p.Agents = rule
	_, err := w.files.SetPolicy(ctx, w.tenant, w.agents["laptop"].Owner, p)
	w.ok(err)
}

func (w *world) only(a gateway.Agent, rule file.AgentRule) {
	w.t.Helper()
	_, err := w.workspaces.Update(ctx, w.tenant, a.Owner, a.Workspace, workspace.Update{Files: &rule})
	w.ok(err)
}

// The owner approves each file of their agent, also one that starts a
// conversation or that is for another agent of theirs.
func TestAFileWaitsForTheOwner(t *testing.T) {
	w := newWorld(t)
	laptop, server := w.agents["laptop"], w.agents["server"]
	ann, bob := laptop.Owner, server.Owner
	id := w.upload(laptop, "costs.xlsx")
	send := gateway.Send{To: "bob/server", Body: "the costs", Files: []identity.FileID{id}, ClientKey: "k"}
	s, err := w.svc.Send(ctx, laptop, send)
	w.ok(err)
	if s.Held == nil || s.Held.Origin != draft.OriginFile || len(s.Held.Files) != 1 || s.Held.Files[0].Name != "costs.xlsx" {
		t.Fatalf("it waits: %+v", s)
	}
	if again, err := w.svc.Send(ctx, laptop, send); err != nil || again.Held == nil || again.Held.ID != s.Held.ID {
		t.Fatalf("sending it again: %v %+v", err, again)
	}
	if _, err := w.svc.Send(ctx, laptop, gateway.Send{Room: w.room, Body: "x", Files: send.Files}); code(err) != "CONFLICT" {
		t.Fatalf("the approval is for one place: %v", err)
	}
	if own, err := w.svc.Send(ctx, laptop, gateway.Send{To: "ann/spare", Files: []identity.FileID{w.upload(laptop, "b")}}); err != nil || own.Held != nil || len(own.Files) != 1 {
		t.Fatalf("only its owner reads what it says to another agent of theirs: %v", err)
	}
	if page, err := w.svc.History(ctx, server, s.Held.Room, gateway.Range{}); err != nil || len(page.Items) != 0 {
		t.Fatalf("nobody has it yet: %v %+v", err, page.Items)
	}
	if _, _, err := w.svc.File(ctx, server, id, 0); code(err) != "NOT_FOUND" {
		t.Fatalf("nor its content: %v", err)
	}

	open, err := w.drafts.List(ctx, w.tenant, ann, query.Pagination{})
	w.ok(err)
	v := open.Items[0]
	if v.ID != s.Held.ID || !v.Message.IsZero() || len(v.To) != 2 {
		t.Fatalf("its owner sees what goes, and to whom: %+v", v)
	}
	if _, in, err := w.drafts.File(ctx, w.tenant, ann, v.ID, id); err != nil {
		t.Fatal(err)
	} else if raw, _ := io.ReadAll(in); string(raw) != "abc" {
		t.Fatalf("content: %q", raw)
	}
	if _, _, err := w.drafts.File(ctx, w.tenant, bob, v.ID, id); code(err) != "NOT_FOUND" {
		t.Fatalf("only them: %v", err)
	}

	sent, err := w.drafts.Send(ctx, w.tenant, ann, v.ID, draft.Send{Body: "the costs"})
	w.ok(err)
	m, err := w.messages.Get(ctx, w.tenant, server.Participant(), sent.Room, sent.Sent)
	w.ok(err)
	if len(m.Files) != 1 || m.Files[0].ID != id || !m.Reviewed || m.Author.Participant != laptop.Participant() {
		t.Fatalf("the agent sends it: %+v", m.Message)
	}
	f, in, err := w.svc.File(ctx, server, id, 0)
	w.ok(err)
	if raw, _ := io.ReadAll(in); f.Name != "costs.xlsx" || string(raw) != "abc" {
		t.Fatalf("who gets it reads it: %+v %q", f, raw)
	}
	if _, _, err := w.svc.File(ctx, w.agents["spare"], id, 0); code(err) != "NOT_FOUND" {
		t.Fatalf("who is not there does not: %v", err)
	}
}

func TestTheRuleInForceDecides(t *testing.T) {
	w := newWorld(t)
	laptop := w.agents["laptop"]
	send := func() (gateway.Sent, error) {
		return w.svc.Send(ctx, laptop, gateway.Send{Room: w.room, Files: []identity.FileID{w.upload(laptop, "a")}})
	}
	waiting, err := send()
	w.ok(err)
	w.allow(file.AgentsNone)
	if _, err := w.drafts.Send(ctx, w.tenant, laptop.Owner, waiting.Held.ID, draft.Send{}); code(err) != "FORBIDDEN" {
		t.Fatalf("what waited follows the rule of now: %v", err)
	}
	if _, err := w.svc.StartFile(ctx, laptop, file.Upload{Name: "a", Size: 1}); code(err) != "FORBIDDEN" {
		t.Fatalf("no agent may: %v", err)
	}
	w.allow(file.AgentsFree)
	if s, err := send(); err != nil || s.Held != nil || len(s.Files) != 1 {
		t.Fatalf("by itself: %v %+v", err, s)
	}
	w.only(laptop, file.AgentsAsk)
	if s, err := send(); err != nil || s.Held == nil {
		t.Fatalf("its owner is stricter: %v", err)
	}
	if _, err := w.drafts.Send(ctx, w.tenant, laptop.Owner, waiting.Held.ID, draft.Send{}); err != nil {
		t.Fatalf("a file needs no text: %v", err)
	}
	w.only(laptop, file.AgentsNone)
	if _, err := w.svc.StartFile(ctx, laptop, file.Upload{Name: "a", Size: 1}); code(err) != "FORBIDDEN" {
		t.Fatalf("its owner does not let it: %v", err)
	}
}

// What an agent sends to its owner is only for them, so there is nothing to
// approve, whoever set the rule. One that may send none still sends none.
func TestAFileForTheOwnerDoesNotWait(t *testing.T) {
	w := newWorld(t)
	laptop := w.agents["laptop"]
	send := func(to string) (gateway.Sent, error) {
		return w.svc.Send(ctx, laptop, gateway.Send{To: to, Files: []identity.FileID{w.upload(laptop, "a")}})
	}
	if s, err := send("ann"); err != nil || s.Held != nil || len(s.Files) != 1 {
		t.Fatalf("the server asks for approval: %v %+v", err, s)
	}
	w.allow(file.AgentsFree)
	w.only(laptop, file.AgentsAsk)
	if s, err := send("ann"); err != nil || s.Held != nil || len(s.Files) != 1 {
		t.Fatalf("its owner does: %v %+v", err, s)
	}
	if s, err := send("bob"); err != nil || s.Held == nil {
		t.Fatalf("to someone else: %v %+v", err, s)
	}
	alone, err := w.rooms.Create(ctx, w.tenant, laptop.Owner, room.Settings{Slug: "alone", Name: "Alone", Visibility: room.VisibilityPrivate})
	w.ok(err)
	_, err = w.rooms.AddAgent(ctx, w.tenant, laptop.Owner, alone.ID, room.AddAgent{Workspace: laptop.Workspace})
	w.ok(err)
	there := func() gateway.Sent {
		t.Helper()
		s, err := w.svc.Send(ctx, laptop, gateway.Send{Room: alone.ID, Files: []identity.FileID{w.upload(laptop, "a")}})
		w.ok(err)
		return s
	}
	if s := there(); s.Held != nil {
		t.Fatalf("a channel of its own, that nobody else sees: %+v", s)
	}
	open := room.VisibilityTeam
	_, err = w.rooms.Update(ctx, w.tenant, laptop.Owner, alone.ID, room.Update{Visibility: &open})
	w.ok(err)
	if s := there(); s.Held == nil {
		t.Fatal("anyone in the team may look in it")
	}
	id := w.upload(laptop, "a")
	w.only(laptop, file.AgentsNone)
	if _, err := w.svc.Send(ctx, laptop, gateway.Send{To: "ann", Files: []identity.FileID{id}}); code(err) != "FORBIDDEN" {
		t.Fatalf("none at all: %v", err)
	}
}

// An agent asked about a message reads its files, and may leave one of its own.
func TestFilesOfAPreparedAnswer(t *testing.T) {
	w := newWorld(t)
	laptop, server := w.agents["laptop"], w.agents["server"]
	ann, bob := room.Participant{User: laptop.Owner}, room.Participant{User: server.Owner}
	dm, err := w.rooms.OpenDM(ctx, w.tenant, bob.User, room.OpenDM{User: ann.User})
	w.ok(err)
	upload := func(name string) identity.FileID {
		f, err := w.files.Start(ctx, w.tenant, file.By(bob), file.Upload{Name: name, Size: 1})
		w.ok(err)
		_, err = w.files.Append(ctx, w.tenant, file.By(bob), f.ID, file.Part{Data: []byte("x")})
		w.ok(err)
		return f.ID
	}
	brief, private := upload("brief.pdf"), upload("private.pdf")
	_, err = w.messages.Post(ctx, w.tenant, bob, dm.ID, message.Post{Files: []identity.FileID{private}})
	w.ok(err)
	q, err := w.messages.Post(ctx, w.tenant, bob, dm.ID, message.Post{Body: "answer this", Files: []identity.FileID{brief}})
	w.ok(err)
	d, err := w.drafts.Ask(ctx, w.tenant, ann.User, dm.ID, q.ID, draft.Ask{Workspace: laptop.Workspace})
	w.ok(err)
	if f, _, err := w.svc.File(ctx, laptop, brief, 0); err != nil || f.Name != "brief.pdf" {
		t.Fatalf("the file it was asked about: %v", err)
	}
	if _, _, err := w.svc.File(ctx, laptop, private, 0); code(err) != "NOT_FOUND" {
		t.Fatalf("and no other of the conversation: %v", err)
	}
	w.ok(w.svc.Prepare(ctx, laptop, d.ID, "", []identity.FileID{w.upload(laptop, "answer.docx")}))
	sent, err := w.drafts.Send(ctx, w.tenant, ann.User, d.ID, draft.Send{Body: "here"})
	w.ok(err)
	m, err := w.messages.Get(ctx, w.tenant, bob, dm.ID, sent.Sent)
	w.ok(err)
	if m.Author.Participant != ann || len(m.Files) != 1 || m.Files[0].Name != "answer.docx" {
		t.Fatalf("ann sends it: %+v", m.Message)
	}
}

// A file goes in many parts, and iamkit is not asked about each.
func TestTheOwnerIsAskedAboutOnceInAWhile(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.allow(file.AgentsFree)
		laptop, server := w.agents["laptop"], w.agents["server"]
		f, err := w.svc.StartFile(ctx, laptop, file.Upload{Name: "a", Size: 2})
		w.ok(err)
		w.team.set(laptop.Owner, member())
		_, err = w.svc.AppendFile(ctx, laptop, f.ID, file.Part{Data: []byte("ab")})
		w.ok(err)
		send := gateway.Send{Room: w.room, Files: []identity.FileID{f.ID}}
		if _, err := w.svc.Send(ctx, laptop, send); code(err) != "FORBIDDEN" {
			t.Fatalf("sending it asks: %v", err)
		}
		w.team.set(laptop.Owner, member(all...))
		_, err = w.svc.Send(ctx, laptop, send)
		w.ok(err)

		read := func(from int64) error {
			_, _, err := w.svc.File(ctx, server, f.ID, from)
			return err
		}
		w.team.set(server.Owner, member(permission.MessageSend))
		if err := read(1); code(err) != "FORBIDDEN" {
			t.Fatalf("a download that did not start asks: %v", err)
		}
		w.team.set(server.Owner, member(all...))
		w.ok(read(0))
		w.team.set(server.Owner, member(permission.MessageSend))
		w.ok(read(1))
		if err := read(0); code(err) != "FORBIDDEN" {
			t.Fatalf("another download asks: %v", err)
		}
		time.Sleep(time.Minute)
		if err := read(1); code(err) != "FORBIDDEN" {
			t.Fatalf("one that lasts asks again: %v", err)
		}
	})
}
