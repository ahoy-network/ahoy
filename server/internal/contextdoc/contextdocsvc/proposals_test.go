package contextdocsvc_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// guarded is a world whose room wants a person to approve what agents write.
func guarded(t *testing.T) *world {
	t.Helper()
	w, yes := newWorld(t), true
	_, err := w.rooms.Update(ctx, w.tenant, w.who["ann"].User, w.room.Room, room.Update{ContextRequiresApproval: &yes})
	w.ok(err)
	return w
}

func (w *world) propose(section contextdoc.Section, base int64, body string) contextdoc.ProposalView {
	w.t.Helper()
	saved, err := w.svc.Save(ctx, w.room, w.who["laptop"], section, contextdoc.Save{Base: base, Body: body, Tool: "claude"})
	w.ok(err)
	if saved.Proposal == nil || saved.Number != base {
		w.t.Fatalf("it has to wait: %+v", saved)
	}
	return *saved.Proposal
}

func (w *world) waiting(filter contextdoc.ProposalFilter) []contextdoc.ProposalView {
	w.t.Helper()
	page, err := w.svc.Proposals(ctx, w.room, w.who["eve"], filter, query.Pagination{})
	w.ok(err)
	return page.Items
}

func TestAPersonApprovesWhatAnAgentProposes(t *testing.T) {
	w := guarded(t)
	w.save(w.room, "bob", goal, 0, "ship it")
	p := w.propose(goal, 1, "ship it today")
	if p.By.Handle != "ann/laptop" || p.Base != 1 || p.Author.Tool != "claude" || p.State != contextdoc.ProposalPending {
		t.Fatalf("proposal: %+v", p)
	}
	doc, err := w.svc.Get(ctx, w.room, w.who["eve"])
	w.ok(err)
	if doc.Sections[0].Body != "ship it" {
		t.Fatalf("the section waits: %+v", doc.Sections[0])
	}
	if got := w.waiting(contextdoc.ProposalFilter{}); len(got) != 1 || !reflect.DeepEqual(got[0], p) {
		t.Fatalf("waiting: %+v", got)
	}

	for range 2 { // approving again gives the same version
		v, err := w.svc.Approve(ctx, w.room, w.who["bob"], p.ID, contextdoc.Approve{Base: 1})
		w.ok(err)
		if v.Number != 2 || v.Body != "ship it today" || v.By.Handle != "ann/laptop" || v.Author.Tool != "claude" ||
			v.ApprovedBy != w.who["bob"].User || v.Approver.Handle != "bob" {
			t.Fatalf("approved: %+v", v)
		}
	}
	if code(w.svc.Reject(ctx, w.room, w.who["ann"], p.ID)) != conflict {
		t.Fatal("rejecting what was approved")
	}
	if got := w.waiting(contextdoc.ProposalFilter{}); len(got) != 0 {
		t.Fatalf("still waiting: %+v", got)
	}
	want := []string{contextdoc.EventChanged, contextdoc.EventProposed, contextdoc.EventChanged, contextdoc.EventProposalDecided}
	if got := w.events.Types(); !reflect.DeepEqual(got, want) {
		t.Fatalf("events: %v", got)
	}
	events := w.events.Events()
	if by := events[3].Actor; by.User != w.who["bob"].User || !by.Workspace.IsZero() {
		t.Fatalf("who decided: %+v", by)
	}
	for _, e := range events {
		if strings.Contains(e.Summary+string(e.Payload), "ship it") {
			t.Fatalf("an event carries the text: %+v", e)
		}
	}
}

func TestRejectingLeavesTheSectionAsItIs(t *testing.T) {
	w := guarded(t)
	p := w.propose(goal, 0, "mine")
	for range 2 {
		w.ok(w.svc.Reject(ctx, w.room, w.who["ann"], p.ID))
	}
	if _, err := w.svc.Approve(ctx, w.room, w.who["ann"], p.ID, contextdoc.Approve{}); code(err) != conflict {
		t.Fatalf("approving what was rejected: %v", err)
	}
	if got := w.events.Types(); len(got) != 2 {
		t.Fatalf("events: %v", got)
	}
	if v, err := w.svc.Get(ctx, w.room, w.who["ann"]); err != nil || v.Sections[0].Number != 0 {
		t.Fatalf("section: %+v %v", v, err)
	}
	if again := w.propose(goal, 0, "mine"); again.ID == p.ID {
		t.Fatal("a rejected text can be proposed again")
	}
}

func TestAnAgentHasOneProposalPerSection(t *testing.T) {
	w := guarded(t)
	first := w.propose(goal, 0, "one")
	if again := w.propose(goal, 0, "one"); again.ID != first.ID {
		t.Fatalf("a repeated request gives the same proposal: %+v", again)
	}
	second, aside := w.propose(goal, 0, "two"), w.propose(contextdoc.SectionStatus, 0, "one")
	if got := w.waiting(contextdoc.ProposalFilter{}); len(got) != 2 {
		t.Fatalf("waiting: %+v", got)
	}
	if got := w.waiting(contextdoc.ProposalFilter{Section: contextdoc.SectionStatus}); len(got) != 1 || got[0].ID != aside.ID {
		t.Fatalf("of a section: %+v", got)
	}
	if _, err := w.svc.Approve(ctx, w.room, w.who["ann"], first.ID, contextdoc.Approve{}); code(err) != conflict {
		t.Fatalf("approving a text its agent replaced: %v", err)
	}
	if v, err := w.svc.Approve(ctx, w.room, w.who["ann"], second.ID, contextdoc.Approve{}); err != nil || v.Body != "two" {
		t.Fatalf("approved: %+v %v", v, err)
	}
	if got := len(w.events.Events()); got != 5 {
		t.Fatalf("events: %v", w.events.Types())
	}
}

func TestApprovingComparesWithTheCurrentVersion(t *testing.T) {
	w := guarded(t)
	p := w.propose(goal, 0, "the agent's")
	w.save(w.room, "ann", goal, 0, "ann's")
	if _, err := w.svc.Approve(ctx, w.room, w.who["ann"], p.ID, contextdoc.Approve{Base: 0}); code(err) != conflict {
		t.Fatalf("approving over a version nobody compared: %v", err)
	}
	if got := w.waiting(contextdoc.ProposalFilter{}); len(got) != 1 {
		t.Fatalf("it keeps waiting: %+v", got)
	}
	if v, err := w.svc.Approve(ctx, w.room, w.who["ann"], p.ID, contextdoc.Approve{Base: 1}); err != nil || v.Number != 2 {
		t.Fatalf("approved having seen it: %+v %v", v, err)
	}

	if _, err := w.svc.Save(ctx, w.room, w.who["laptop"], goal, contextdoc.Save{Base: 1, Body: "late"}); code(err) != conflict {
		t.Fatalf("proposing from an old version: %v", err)
	}
	saved, err := w.svc.Save(ctx, w.room, w.who["laptop"], goal, contextdoc.Save{Base: 2, Body: "the agent's"})
	if err != nil || saved.Proposal != nil || saved.Number != 2 {
		t.Fatalf("what it already says needs nobody: %+v %v", saved, err)
	}
}

func TestWhoDecides(t *testing.T) {
	w := guarded(t)
	p := w.propose(goal, 0, "mine")
	for who, want := range map[string]string{"laptop": forbidden, "eve": forbidden, "dan": notFound, "spare": notFound} {
		if _, err := w.svc.Approve(ctx, w.room, w.who[who], p.ID, contextdoc.Approve{}); code(err) != want {
			t.Errorf("%s approves: %v", who, err)
		}
		if err := w.svc.Reject(ctx, w.room, w.who[who], p.ID); code(err) != want {
			t.Errorf("%s rejects: %v", who, err)
		}
	}
	if _, err := w.svc.Proposals(ctx, w.room, w.who["dan"], contextdoc.ProposalFilter{}, query.Pagination{}); code(err) != notFound {
		t.Errorf("reading from outside: %v", err)
	}
	if _, err := w.svc.Approve(ctx, w.room, w.who["ann"], identity.NewContextProposalID(), contextdoc.Approve{}); code(err) != notFound {
		t.Errorf("one that does not exist: %v", err)
	}
	if _, err := w.svc.Approve(ctx, w.room, w.who["ann"], p.ID, contextdoc.Approve{Base: -1}); code(err) != invalid {
		t.Errorf("a bad base: %v", err)
	}
	for who, want := range map[string][]contextdoc.Action{
		"bob": {contextdoc.ActionEdit, contextdoc.ActionDecide}, "laptop": {contextdoc.ActionPropose}, "eve": {},
	} {
		if doc, err := w.svc.Get(ctx, w.room, w.who[who]); err != nil || !reflect.DeepEqual(doc.Actions, want) {
			t.Errorf("%s may %v %v", who, doc.Actions, err)
		}
	}
	w.save(w.room, "bob", contextdoc.SectionStatus, 0, "a person needs nobody")
	if _, err := w.svc.Revert(ctx, w.room, w.who["laptop"], contextdoc.SectionStatus, contextdoc.Revert{Base: 1, Version: 1}); code(err) != forbidden {
		t.Errorf("an agent reverting: %v", err)
	}
	w.save(w.laptop, "laptop", private, 0, "its own workspace needs nobody")
}

func TestAProposalOutlivesTheSetting(t *testing.T) {
	w, no := guarded(t), false
	p := w.propose(goal, 0, "mine")
	_, err := w.rooms.Update(ctx, w.tenant, w.who["ann"].User, w.room.Room, room.Update{ContextRequiresApproval: &no})
	w.ok(err)
	w.save(w.room, "laptop", contextdoc.SectionStatus, 0, "straight in")
	if v, err := w.svc.Approve(ctx, w.room, w.who["ann"], p.ID, contextdoc.Approve{}); err != nil || v.Number != 1 {
		t.Fatalf("approved: %+v %v", v, err)
	}
}

func TestWhatWaitsForAPersonInEveryRoom(t *testing.T) {
	w := guarded(t)
	p := w.propose(goal, 0, "mine")
	ann := w.who["ann"].User
	other, err := w.rooms.Create(ctx, w.tenant, ann, room.Settings{Slug: "ops", Name: "Ops", ContextRequiresApproval: true})
	w.ok(err)
	_, err = w.rooms.AddAgent(ctx, w.tenant, ann, other.ID, room.AddAgent{Workspace: w.who["laptop"].Workspace})
	w.ok(err)
	saved, err := w.svc.Save(ctx, contextdoc.OfRoom(w.tenant, other.ID), w.who["laptop"], goal, contextdoc.Save{Base: 0, Body: "theirs"})
	w.ok(err)
	q := *saved.Proposal

	waiting := func(who string) []string {
		t.Helper()
		page, err := w.svc.Waiting(ctx, w.tenant, w.who[who].User, query.Pagination{})
		w.ok(err)
		out := []string{}
		for _, x := range page.Items {
			if x.By.Handle != "ann/laptop" {
				t.Errorf("by: %+v", x.By)
			}
			out = append(out, x.Room.Slug+" "+x.ID.String())
		}
		if page.Page.Total != len(out) {
			t.Errorf("%s total: %+v", who, page.Page)
		}
		return out
	}
	for who, want := range map[string][]string{
		"ann": {"launch " + p.ID.String(), "ops " + q.ID.String()},
		"bob": {"launch " + p.ID.String()}, // not in ops
		"eve": {},                          // an observer does not decide
		"dan": {},
	} {
		if got := waiting(who); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, want %v", who, got, want)
		}
	}
	w.ok(w.svc.Reject(ctx, w.room, w.who["bob"], p.ID))
	if got := waiting("ann"); !reflect.DeepEqual(got, []string{"ops " + q.ID.String()}) {
		t.Errorf("after deciding: %v", got)
	}
}

func TestADeletedAgentTakesItsContextAndWithdrawsWhatItProposed(t *testing.T) {
	w := guarded(t)
	w.save(w.laptop, "ann", public, 0, "about me")
	p := w.propose(goal, 0, "mine")
	w.ok(w.agents.Delete(ctx, w.tenant, w.who["ann"].User, w.who["laptop"].Workspace))
	before := len(w.events.Types())
	for range 2 { // the event may be delivered again
		w.ok(w.svc.ForgetWorkspace(ctx, w.tenant, w.who["laptop"].Workspace))
	}
	if got := w.waiting(contextdoc.ProposalFilter{}); len(got) != 0 {
		t.Fatalf("still waiting: %+v", got)
	}
	if _, err := w.svc.Approve(ctx, w.room, w.who["ann"], p.ID, contextdoc.Approve{}); code(err) != conflict {
		t.Fatalf("approving what was withdrawn: %v", err)
	}
	if _, err := w.svc.Get(ctx, w.laptop, w.who["ann"]); code(err) != notFound {
		t.Fatalf("the agent's own context: %v", err)
	}
	got := w.events.Events()[before:]
	if len(got) != 1 || got[0].Type != contextdoc.EventProposalDecided || got[0].Actor.Workspace != w.who["laptop"].Workspace ||
		!strings.Contains(got[0].Summary, "Withdrew") || !strings.Contains(string(got[0].Payload), `"withdrawn"`) {
		t.Fatalf("events: %+v", got)
	}
}
