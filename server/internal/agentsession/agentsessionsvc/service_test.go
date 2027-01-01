package agentsessionsvc_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/agentsession"
	"github.com/ahoy-network/ahoy/server/internal/agentsession/adapters/agentsessionmem"
	"github.com/ahoy-network/ahoy/server/internal/agentsession/agentsessionsvc"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacemem"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacesvc"
)

var ctx = context.Background()

type fixture struct {
	t                        *testing.T
	svc                      *agentsessionsvc.Service
	events                   *eventtest.Recorder
	tenant, abroad           identity.TenantID
	ann, bob                 identity.UserID
	backend, laptop, foreign identity.WorkspaceID
	travel                   identity.WorkspaceID // of ann, in abroad
	desk                     agentsession.Credential
	now                      time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{
		t: t, tenant: identity.NewTenantID(), abroad: identity.NewTenantID(), ann: identity.NewUserID(), bob: identity.NewUserID(), events: &eventtest.Recorder{},
		desk: agentsession.Credential{Machine: identity.NewMachineID()}, now: time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC),
	}
	workspaces := workspacesvc.New(workspacemem.New(), platformoss.UnlimitedPlans{}, txn.Inline{}, &eventtest.Recorder{})
	create := func(tenant identity.TenantID, owner identity.UserID, handle string) identity.WorkspaceID {
		w, err := workspaces.Create(ctx, tenant, owner, workspace.Create{Handle: handle, Name: handle})
		if err != nil {
			t.Fatal(err)
		}
		return w.ID
	}
	f.backend, f.laptop, f.foreign = create(f.tenant, f.ann, "backend"), create(f.tenant, f.ann, "laptop"), create(f.tenant, f.bob, "server")
	f.travel = create(f.abroad, f.ann, "travel")
	f.svc = agentsessionsvc.New(agentsessionsvc.Deps{Repository: agentsessionmem.New(), Workspaces: workspaces, Tx: txn.Inline{}, Events: f.events}).
		WithClock(func() time.Time { return f.now })
	return f
}

func (f *fixture) chat() agentsession.Ref {
	return agentsession.Ref{ID: identity.NewAgentSessionID(), Credential: f.desk}
}

func (f *fixture) attach(ref agentsession.Ref, to identity.WorkspaceID) agentsession.Attachment {
	f.t.Helper()
	got, err := f.svc.Attach(ctx, f.tenant, f.ann, agentsession.Attach{Ref: ref, Workspace: to, Tool: "claude-code"})
	if err != nil {
		f.t.Fatal(err)
	}
	return got
}

// at returns the workspace a session speaks as, or zero.
func (f *fixture) at(ref agentsession.Ref) identity.WorkspaceID {
	f.t.Helper()
	s, err := f.svc.Active(ctx, ref)
	if code(err) == errx.TypeNotFound {
		return identity.WorkspaceID{}
	}
	if err != nil {
		f.t.Fatal(err)
	}
	return s.Workspace
}

func (f *fixture) list() []agentsession.Presence {
	f.t.Helper()
	got, err := f.svc.List(ctx, f.tenant, f.ann)
	if err != nil {
		f.t.Fatal(err)
	}
	return got
}

// said returns the published events, with the reason of the ones that have it.
func (f *fixture) said() []string {
	out := []string{}
	for _, e := range f.events.Events() {
		var p struct {
			Reason string `json:"reason"`
		}
		if err := json.Unmarshal(e.Payload, &p); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, e.Type+":"+p.Reason)
	}
	return out
}

func code(err error) errx.Type {
	var e *errx.Error
	if errx.As(err, &e) {
		return e.Type
	}
	return ""
}

func TestAnotherSessionTakesThePlaceAndTheFirstDoesNotComeBack(t *testing.T) {
	f := newFixture(t)
	first, second := f.chat(), f.chat()
	if f.attach(first, f.backend).Replaced {
		t.Fatal("nobody was there")
	}
	if !f.attach(second, f.backend).Replaced {
		t.Fatal("it does not say that it took someone's place")
	}
	if !f.at(first).IsZero() || f.at(second) != f.backend || len(f.list()) != 1 {
		t.Fatalf("first in %s, second in %s, %d attached", f.at(first), f.at(second), len(f.list()))
	}
	want := []string{"agentsession.attached:", "agentsession.detached:replaced", "agentsession.attached:"}
	if got := f.said(); !slices.Equal(got, want) {
		t.Fatalf("events %v, want %v", got, want)
	}
}

func TestASessionThatMovesLeavesTheFirstWorkspace(t *testing.T) {
	f := newFixture(t)
	chat := f.chat()
	f.attach(chat, f.backend)
	if f.attach(chat, f.laptop).Replaced {
		t.Fatal("moving is not taking someone's place")
	}
	if there := f.list(); f.at(chat) != f.laptop || len(there) != 1 {
		t.Fatalf("it is in %s, %d attached", f.at(chat), len(there))
	}
	want := []string{"agentsession.attached:", "agentsession.detached:moved", "agentsession.attached:"}
	if got := f.said(); !slices.Equal(got, want) {
		t.Fatalf("events %v, want %v", got, want)
	}
}

func TestAttachingAgainChangesNothing(t *testing.T) {
	f := newFixture(t)
	chat := f.chat()
	first := f.attach(chat, f.backend)
	f.now = f.now.Add(time.Minute)
	again := f.attach(chat, f.backend)
	if again.Replaced || !again.Session.AttachedAt.Equal(first.Session.AttachedAt) || len(f.said()) != 1 {
		t.Fatalf("again: %+v, events %v", again, f.said())
	}
}

func TestSomeoneElsesWorkspaceIsNotFound(t *testing.T) {
	f := newFixture(t)
	_, err := f.svc.Attach(ctx, f.tenant, f.ann, agentsession.Attach{Ref: f.chat(), Workspace: f.foreign})
	if code(err) != errx.TypeNotFound || len(f.said()) != 0 {
		t.Fatalf("got %v, events %v", err, f.said())
	}
}

func TestASessionNeedsAnIDAndOneCredential(t *testing.T) {
	f := newFixture(t)
	both := f.chat()
	both.Credential.Key = identity.NewWorkspaceKeyID()
	for name, ref := range map[string]agentsession.Ref{
		"no id": {Credential: f.desk}, "no credential": {ID: identity.NewAgentSessionID()}, "two credentials": both,
	} {
		if _, err := f.svc.Attach(ctx, f.tenant, f.ann, agentsession.Attach{Ref: ref, Workspace: f.backend}); code(err) != errx.TypeValidation {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err := f.svc.Active(ctx, ref); code(err) != errx.TypeValidation {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestASilentSessionIsOfflineAndComesBackByItself(t *testing.T) {
	f := newFixture(t)
	chat := f.chat()
	f.attach(chat, f.backend)
	for range 4 { // a sign of life every 30 seconds keeps it online
		f.now = f.now.Add(30 * time.Second)
		if f.at(chat) != f.backend || !f.list()[0].Online {
			t.Fatal("it went offline while it was alive")
		}
	}
	f.now = f.now.Add(2 * time.Minute)
	if there := f.list(); len(there) != 1 || there[0].Online {
		t.Fatalf("a silent session: %+v", there)
	}
	if f.at(chat) != f.backend || !f.list()[0].Online {
		t.Fatal("it did not come back")
	}
	want := []string{"agentsession.attached:", "agentsession.returned:"}
	if got := f.said(); !slices.Equal(got, want) {
		t.Fatalf("events %v, want %v", got, want)
	}
}

func TestAKeySessionStaysOnlineLonger(t *testing.T) {
	f := newFixture(t)
	f.attach(agentsession.Ref{ID: identity.NewAgentSessionID(), Credential: agentsession.Credential{Key: identity.NewWorkspaceKeyID()}}, f.backend)
	f.now = f.now.Add(29 * time.Minute)
	if !f.list()[0].Online {
		t.Fatal("offline before its MCP session closes")
	}
	f.now = f.now.Add(2 * time.Minute)
	if f.list()[0].Online {
		t.Fatal("online for ever")
	}
}

func TestDetachLeavesTheWorkspace(t *testing.T) {
	f := newFixture(t)
	chat := f.chat()
	f.attach(chat, f.backend)
	left, err := f.svc.Detach(ctx, chat, agentsession.ReasonAsked)
	if err != nil || left.Workspace != f.backend || !f.at(chat).IsZero() {
		t.Fatalf("left %+v, %v", left, err)
	}
	if _, err := f.svc.Detach(ctx, chat, agentsession.ReasonAsked); code(err) != errx.TypeNotFound {
		t.Fatalf("leaving twice: %v", err)
	}
	if got := f.said(); got[len(got)-1] != "agentsession.detached:asked" {
		t.Fatalf("events %v", got)
	}
}

func TestWhenItWasLastSeenOutlivesTheSession(t *testing.T) {
	f := newFixture(t)
	seen := func() map[identity.WorkspaceID]time.Time {
		t.Helper()
		got, err := f.svc.LastSeen(ctx, f.tenant, []identity.WorkspaceID{f.backend, f.laptop})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	chat := f.chat()
	f.attach(chat, f.backend)
	if len(seen()) != 0 {
		t.Fatalf("nobody has left: %v", seen())
	}
	last := f.now
	f.now = f.now.Add(time.Hour) // silent since then, and only now it is taken out
	if err := f.svc.EndCredential(ctx, f.desk); err != nil {
		t.Fatal(err)
	}
	if got := seen(); len(got) != 1 || !got[f.backend].Equal(last) {
		t.Fatalf("last seen %v, want %v in %s", got, last, f.backend)
	}
}

func TestARevokedCredentialTakesItsSessionsOutAndNoOthers(t *testing.T) {
	f := newFixture(t)
	gone, stays := f.chat(), agentsession.Ref{ID: identity.NewAgentSessionID(), Credential: agentsession.Credential{Machine: identity.NewMachineID()}}
	f.attach(gone, f.backend)
	f.attach(stays, f.laptop)
	for range 2 { // the event may be delivered again
		if err := f.svc.EndCredential(ctx, f.desk); err != nil {
			t.Fatal(err)
		}
	}
	if !f.at(gone).IsZero() || f.at(stays) != f.laptop {
		t.Fatalf("revoked in %s, the other in %s", f.at(gone), f.at(stays))
	}
	if got := f.said(); len(got) != 3 || got[2] != "agentsession.detached:revoked" {
		t.Fatalf("events %v", got)
	}
	if err := f.svc.EndCredential(ctx, agentsession.Credential{}); code(err) != errx.TypeValidation {
		t.Fatalf("no credential: %v", err)
	}
}

func (f *fixture) attachAbroad(ref agentsession.Ref) agentsession.Attachment {
	f.t.Helper()
	got, err := f.svc.Attach(ctx, f.abroad, f.ann, agentsession.Attach{Ref: ref, Workspace: f.travel, Tool: "claude-code"})
	if err != nil {
		f.t.Fatal(err)
	}
	return got
}

func TestASessionGoesFromOneTeamToAnother(t *testing.T) {
	f := newFixture(t)
	chat, other := f.chat(), f.chat()
	f.attach(chat, f.backend)
	f.attach(other, f.laptop)
	f.attachAbroad(chat)
	if f.at(chat) != f.travel || f.at(other) != f.laptop {
		t.Fatalf("it is in %s, the other in %s", f.at(chat), f.at(other))
	}
	if there, err := f.svc.List(ctx, f.tenant, f.ann); err != nil || len(there) != 1 {
		t.Fatalf("it is still in the first team: %+v %v", there, err)
	}
	if got := f.said(); !slices.Equal(got[2:], []string{"agentsession.detached:moved", "agentsession.attached:"}) {
		t.Fatalf("events %v", got)
	}
	f.attach(chat, f.laptop) // back, in place of the other
	if f.at(chat) != f.laptop || !f.at(other).IsZero() {
		t.Fatalf("back in %s, the other in %s", f.at(chat), f.at(other))
	}
}

func TestARevokedCredentialEndsInEveryTeam(t *testing.T) {
	f := newFixture(t)
	here, there := f.chat(), f.chat()
	f.attach(here, f.backend)
	f.attachAbroad(there)
	if err := f.svc.EndCredential(ctx, f.desk); err != nil {
		t.Fatal(err)
	}
	if !f.at(here).IsZero() || !f.at(there).IsZero() {
		t.Fatalf("still in %s and %s", f.at(here), f.at(there))
	}
}

func TestLeavingATeamEndsOnlyWhatIsInIt(t *testing.T) {
	f := newFixture(t)
	here, there := f.chat(), f.chat()
	f.attach(here, f.backend)
	f.attachAbroad(there)
	if err := f.svc.EndOwner(ctx, f.tenant, f.ann); err != nil {
		t.Fatal(err)
	}
	if !f.at(here).IsZero() || f.at(there) != f.travel {
		t.Fatalf("in %s and %s", f.at(here), f.at(there))
	}
}

func TestADeletedWorkspaceLosesItsSessionAndNoOther(t *testing.T) {
	f := newFixture(t)
	gone, stays := f.chat(), agentsession.Ref{ID: identity.NewAgentSessionID(), Credential: agentsession.Credential{Machine: identity.NewMachineID()}}
	f.attach(gone, f.backend)
	f.attach(stays, f.laptop)
	for range 2 { // the event may be delivered again
		if err := f.svc.EndWorkspace(ctx, f.tenant, f.ann, f.backend); err != nil {
			t.Fatal(err)
		}
	}
	if !f.at(gone).IsZero() || f.at(stays) != f.laptop {
		t.Fatalf("deleted in %s, the other in %s", f.at(gone), f.at(stays))
	}
	if got := f.said(); len(got) != 3 || got[2] != "agentsession.detached:deleted" {
		t.Fatalf("events %v", got)
	}
}

func TestAHandedOverWorkspaceLosesTheSessionOfItsFormerOwnerOnly(t *testing.T) {
	f := newFixture(t)
	gone := f.chat()
	f.attach(gone, f.backend)
	if err := f.svc.EndHandedOver(ctx, f.tenant, f.bob, f.backend); err != nil || f.at(gone) != f.backend {
		t.Fatalf("someone else's session stays: %v %v", f.at(gone), err)
	}
	for range 2 { // the event may be delivered again
		if err := f.svc.EndHandedOver(ctx, f.tenant, f.ann, f.backend); err != nil {
			t.Fatal(err)
		}
	}
	if !f.at(gone).IsZero() {
		t.Fatalf("still in %s", f.at(gone))
	}
	if got := f.said(); got[len(got)-1] != "agentsession.detached:handed_over" {
		t.Fatalf("events %v", got)
	}
}

func TestPresenceOfSomeWorkspacesWhoeverOwnsThem(t *testing.T) {
	f := newFixture(t)
	f.attach(f.chat(), f.backend)
	theirs, err := f.svc.Attach(ctx, f.tenant, f.bob, agentsession.Attach{
		Ref:       agentsession.Ref{ID: identity.NewAgentSessionID(), Credential: agentsession.Credential{Key: identity.NewWorkspaceKeyID()}},
		Workspace: f.foreign, Tool: "codex",
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.svc.Presence(ctx, f.tenant, []identity.WorkspaceID{f.foreign, f.laptop})
	if err != nil || len(got) != 1 || got[0].Workspace != f.foreign || !got[0].Online {
		t.Fatalf("presence: %+v %v", got, err)
	}
	if got[0].Via() != "key" || got[0].Tool != "codex" || !got[0].LastSeen().Equal(f.now) {
		t.Fatalf("how it was seen: via %s, tool %s, last seen %v", got[0].Via(), got[0].Tool, got[0].LastSeen())
	}
	f.now = f.now.Add(time.Hour)
	if got, err := f.svc.Presence(ctx, f.tenant, []identity.WorkspaceID{theirs.Session.Workspace}); err != nil || len(got) != 1 || got[0].Online || !got[0].LastSeen().Equal(f.now.Add(-time.Hour)) {
		t.Fatalf("a silent one stays, offline, with when it was last seen: %+v %v", got, err)
	}
	if got, err := f.svc.Presence(ctx, identity.NewTenantID(), []identity.WorkspaceID{f.foreign}); err != nil || len(got) != 0 {
		t.Fatalf("another tenant: %+v %v", got, err)
	}
}

func (f *fixture) report(ref agentsession.Ref, state agentsession.State) bool {
	f.t.Helper()
	at, changed, err := f.svc.Report(ctx, ref, agentsession.Told{State: state})
	if err != nil || at.State != state {
		f.t.Fatalf("report %q: %+v %v", state, at, err)
	}
	return changed
}

func TestASessionTellsWhatItsAgentIsDoing(t *testing.T) {
	f := newFixture(t)
	chat := f.chat()
	if _, _, err := f.svc.Report(ctx, chat, agentsession.Told{State: agentsession.StateWorking}); code(err) != errx.TypeNotFound {
		t.Fatalf("in no workspace: %v", err)
	}
	f.attach(chat, f.backend)
	if s := f.list()[0].State; s != agentsession.StateUnknown {
		t.Fatalf("before it tells: %q", s)
	}
	if !f.report(chat, agentsession.StateWorking) || f.report(chat, agentsession.StateWorking) || !f.report(chat, agentsession.StateWaiting) {
		t.Fatal("only a change is a change")
	}
	if s := f.list()[0].State; s != agentsession.StateWaiting {
		t.Fatalf("kept %q", s)
	}
	for _, bad := range []agentsession.State{agentsession.StateUnknown, "dancing"} {
		if _, _, err := f.svc.Report(ctx, chat, agentsession.Told{State: bad}); code(err) != errx.TypeValidation {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	if got := f.said(); len(got) != 1 {
		t.Fatalf("what an agent does is no event: %v", got)
	}
}

func TestReportingKeepsASessionAlive(t *testing.T) {
	f := newFixture(t)
	chat := f.chat()
	f.attach(chat, f.backend)
	f.report(chat, agentsession.StateWorking)
	f.now = f.now.Add(time.Minute)
	f.report(chat, agentsession.StateWorking)
	f.now = f.now.Add(time.Minute)
	if !f.list()[0].Online {
		t.Fatal("offline a minute after it reported")
	}
}

func TestASessionThatComesBackHasToTellAgain(t *testing.T) {
	f := newFixture(t)
	chat := f.chat()
	f.attach(chat, f.backend)
	f.report(chat, agentsession.StateWorking)
	f.now = f.now.Add(time.Hour)
	f.at(chat)
	if got := f.list()[0]; !got.Online || got.State != agentsession.StateUnknown {
		t.Fatalf("back with what it did an hour ago: %+v", got)
	}
}

func TestWhoeverLeavesLosesEverySession(t *testing.T) {
	f := newFixture(t)
	one, other := f.chat(), f.chat()
	f.attach(one, f.backend)
	f.attach(other, f.laptop)
	for range 2 { // the event may be delivered again
		if err := f.svc.EndOwner(ctx, f.tenant, f.ann); err != nil {
			t.Fatal(err)
		}
	}
	if !f.at(one).IsZero() || !f.at(other).IsZero() || len(f.said()) != 4 {
		t.Fatalf("%s, %s, %v", f.at(one), f.at(other), f.said())
	}
}

func TestALimitedCredentialStaysOnlyInItsTeam(t *testing.T) {
	f := newFixture(t)
	here, there := f.chat(), f.chat()
	f.attach(here, f.backend)
	f.attachAbroad(there)
	for range 2 { // the event may be delivered again
		if err := f.svc.EndElsewhere(ctx, f.desk, f.abroad); err != nil {
			t.Fatal(err)
		}
	}
	if !f.at(here).IsZero() || f.at(there) != f.travel {
		t.Fatalf("in %s and %s", f.at(here), f.at(there))
	}
}

func TestTheEnvironmentsOfABotShareItsWorkspace(t *testing.T) {
	f := newFixture(t)
	key := func() agentsession.Ref {
		return agentsession.Ref{ID: identity.NewAgentSessionID(), Credential: agentsession.Credential{Key: identity.NewWorkspaceKeyID()}}
	}
	attach := func(ref agentsession.Ref, place int) agentsession.Attachment {
		t.Helper()
		got, err := f.svc.Attach(ctx, f.tenant, f.ann, agentsession.Attach{Ref: ref, Workspace: f.backend, Place: place, Tool: "bot"})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	alive := func(want ...int) {
		t.Helper()
		got, err := f.svc.Alive(ctx, f.tenant, f.backend)
		slices.Sort(got)
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("alive %v, want %v (%v)", got, want, err)
		}
	}
	one, two, other := key(), key(), key()
	attach(one, 1)
	if attach(two, 2).Replaced {
		t.Fatal("the second took the place of the first")
	}
	alive(1, 2)
	if _, _, err := f.svc.Report(ctx, one, agentsession.Told{State: agentsession.StateWorking}); err != nil {
		t.Fatal(err)
	}
	if there := f.list(); len(there) != 1 || there[0].State != agentsession.StateWorking || !there[0].Online {
		t.Fatalf("they are one agent, that works: %+v", there)
	}
	if !attach(other, 2).Replaced || f.at(two) != (identity.WorkspaceID{}) || f.at(one) != f.backend {
		t.Fatal("another second takes the place of the second only")
	}
	f.now = f.now.Add(2 * time.Minute)
	f.at(one)
	alive(1) // the other is silent, though its session lasts
	if chat := f.chat(); !f.attach(chat, f.backend).Replaced || f.at(one) != (identity.WorkspaceID{}) || f.at(other) != (identity.WorkspaceID{}) {
		t.Fatal("a chat takes the place of all")
	}
}
