package sessionviewsvc_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/sessionview"
	"github.com/ahoy-network/ahoy/server/internal/sessionview/sessionviewsvc"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacemem"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacesvc"
)

type world struct {
	t          *testing.T
	svc        *sessionviewsvc.Service
	workspaces *workspacesvc.Service
	tenant     identity.TenantID
	owner      identity.UserID
	agent      identity.WorkspaceID
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, tenant: identity.NewTenantID(), owner: identity.NewUserID()}
	w.workspaces = workspacesvc.New(workspacemem.New(), platformoss.UnlimitedPlans{}, txn.Inline{}, &eventtest.Recorder{})
	x, err := w.workspaces.Create(t.Context(), w.tenant, w.owner, workspace.Create{Handle: "laptop", Name: "Laptop"})
	if err != nil {
		t.Fatal(err)
	}
	w.agent, w.svc = x.ID, sessionviewsvc.New(w.workspaces)
	return w
}

func (w *world) look(entries int) sessionview.Viewing {
	w.t.Helper()
	v, err := w.svc.Look(w.t.Context(), w.tenant, w.owner, w.agent, entries)
	if err != nil {
		w.t.Fatal(err)
	}
	return v
}

func (w *world) show(u sessionview.Update) error {
	return w.svc.Show(w.t.Context(), w.tenant, w.owner, w.agent, u)
}

func is(err error, want errx.Type) bool {
	var e *errx.Error
	return errors.As(err, &e) && e.Type == want
}

func heard(c <-chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}

func TestAProgramIsAskedOnlyWhileSomebodyLooks(t *testing.T) {
	w := newWorld(t)
	at := w.svc.Attend(w.tenant, w.agent)
	defer at.Close()
	if !at.Wanted().View.IsZero() || heard(at.Changed()) {
		t.Fatal("asked with nobody looking")
	}
	first := w.look(10)
	one := at.Wanted()
	if one.View.IsZero() || one.Entries != 10 || !heard(at.Changed()) {
		t.Fatalf("wanted %+v", one)
	}
	if err := w.show(sessionview.Update{View: one.View, Status: sessionview.StatusShown, Title: "a"}); err != nil {
		t.Fatal(err)
	}
	if got := first.Take(); len(got) != 1 || got[0].Title != "a" || !heard(first.Ready()) {
		t.Fatalf("shown %+v", got)
	}

	// Another needs it from the start, so all start again with as many as asked.
	second := w.look(0)
	two := at.Wanted()
	if two.View == one.View || two.Entries != sessionview.DefaultEntries || !heard(at.Changed()) {
		t.Fatalf("wanted %+v", two)
	}
	if err := w.show(sessionview.Update{View: one.View, Status: sessionview.StatusShown}); !is(err, errx.TypeConflict) {
		t.Fatalf("an update of the earlier view: %v", err)
	}
	if err := w.show(sessionview.Update{View: two.View, Status: sessionview.StatusShown}); err != nil {
		t.Fatal(err)
	}
	if len(first.Take()) != 1 || len(second.Take()) != 1 {
		t.Fatal("not both saw it")
	}

	first.Close()
	if at.Wanted().View != two.View {
		t.Fatal("one leaving ended it for the other")
	}
	second.Close()
	second.Close()
	if !at.Wanted().View.IsZero() || !heard(at.Changed()) {
		t.Fatal("still asked once nobody looks")
	}
	if err := w.show(sessionview.Update{View: two.View, Status: sessionview.StatusShown}); !is(err, errx.TypeConflict) {
		t.Fatalf("shown to nobody: %v", err)
	}
}

func TestOnlyTheOwnerLooks(t *testing.T) {
	w := newWorld(t)
	for name, who := range map[string]struct {
		tenant identity.TenantID
		user   identity.UserID
	}{
		"a teammate":   {w.tenant, identity.NewUserID()},
		"another team": {identity.NewTenantID(), w.owner},
	} {
		if _, err := w.svc.Look(t.Context(), who.tenant, who.user, w.agent, 0); !is(err, errx.TypeNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAnAgentThatDoesNotShowItsSession(t *testing.T) {
	w := newWorld(t)
	v := w.look(0)
	defer v.Close()
	at := w.svc.Attend(w.tenant, w.agent)
	defer at.Close()
	off := false
	if _, err := w.workspaces.Update(t.Context(), w.tenant, w.owner, w.agent, workspace.Update{ShowSession: &off}); err != nil {
		t.Fatal(err)
	}
	if err := w.show(sessionview.Update{View: at.Wanted().View, Status: sessionview.StatusShown}); !is(err, errx.TypeConflict) {
		t.Errorf("shown: %v", err)
	}
	if !heard(v.Done()) {
		t.Error("who was looking still does")
	}
	if _, err := w.svc.Look(t.Context(), w.tenant, w.owner, w.agent, 0); !is(err, errx.TypeConflict) {
		t.Errorf("looked at: %v", err)
	}
}

func TestUpdatesAreChecked(t *testing.T) {
	w := newWorld(t)
	at := w.svc.Attend(w.tenant, w.agent)
	defer at.Close()
	defer w.look(0).Close()
	good := sessionview.Entry{ID: "a", Kind: sessionview.KindSaid}
	for name, change := range map[string]func(*sessionview.Update){
		"no view":     func(u *sessionview.Update) { u.View = identity.SessionViewID{} },
		"no status":   func(u *sessionview.Update) { u.Status = "" },
		"activity":    func(u *sessionview.Update) { u.Doing.What = "dancing" },
		"no id":       func(u *sessionview.Update) { u.Entries[0].ID = "" },
		"kind":        func(u *sessionview.Update) { u.Entries[0].Kind = "dream" },
		"long output": func(u *sessionview.Update) { u.Entries[0].Output = strings.Repeat("x", sessionview.MaxText+1) },
		"a talk":      func(u *sessionview.Update) { u.Talks = []sessionview.Talk{{ID: "t", State: "lost"}} },
		"no talk id":  func(u *sessionview.Update) { u.Talks = []sessionview.Talk{{Title: "Ann"}} },
		"state":       func(u *sessionview.Update) { u.Entries[0].State = "lost" },
		"long text":   func(u *sessionview.Update) { u.Entries[0].Text = strings.Repeat("x", sessionview.MaxText+1) },
		"many of all": func(u *sessionview.Update) { u.Entries = make([]sessionview.Entry, sessionview.MaxEntries+1) },
	} {
		u := sessionview.Update{View: at.Wanted().View, Status: sessionview.StatusShown, Entries: []sessionview.Entry{good}}
		change(&u)
		if err := w.show(u); !is(err, errx.TypeValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestOneThatFallsBehindIsLetGo(t *testing.T) {
	w := newWorld(t)
	at := w.svc.Attend(w.tenant, w.agent)
	defer at.Close()
	v := w.look(0)
	defer v.Close()
	big := sessionview.Update{View: at.Wanted().View, Status: sessionview.StatusShown}
	for range 100 {
		big.Entries = append(big.Entries, sessionview.Entry{ID: "a", Kind: sessionview.KindAnswer, Text: strings.Repeat("x", sessionview.MaxText)})
	}
	for range 5 {
		if err := w.show(big); err != nil {
			t.Fatal(err)
		}
	}
	if !heard(v.Done()) {
		t.Fatal("it keeps piling up")
	}
}

func TestEachEnvironmentStartsAgainByItself(t *testing.T) {
	w := newWorld(t)
	at := w.svc.Attend(w.tenant, w.agent)
	defer at.Close()
	v := w.look(0)
	defer v.Close()
	for _, u := range []sessionview.Update{{Place: 1, Title: "old", Reset: true}, {Place: 2, Reset: true}, {Place: 1, Title: "new", Reset: true}} {
		u.View, u.Status = at.Wanted().View, sessionview.StatusShown
		if err := w.show(u); err != nil {
			t.Fatal(err)
		}
	}
	got := v.Take()
	if len(got) != 2 || got[0].Place != 2 || got[1].Title != "new" {
		t.Fatalf("got %+v", got)
	}
}

func TestStopEndsEveryView(t *testing.T) {
	w := newWorld(t)
	before := w.look(0)
	w.svc.Stop()
	after, err := w.svc.Look(context.Background(), w.tenant, w.owner, w.agent, 0)
	if err != nil || !heard(before.Done()) || !heard(after.Done()) {
		t.Fatalf("still open: %v", err)
	}
	before.Close()
	after.Close()
}
