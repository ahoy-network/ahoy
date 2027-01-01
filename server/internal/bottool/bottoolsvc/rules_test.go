package bottoolsvc_test

import (
	"encoding/json"
	"maps"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// linear is given to the bot, which found what it can do.
func (w *world) linear() bottool.Tool {
	w.t.Helper()
	tool := w.add("linear")
	v, err := w.svc.Connect(w.t.Context(), w.tenant, w.ann, w.helper, tool.ID, key("k"))
	w.ok(err)
	if v.Connected.Rules.Mode != bottool.ModeAsk {
		w.t.Fatalf("a new one may %q", v.Connected.Rules.Mode)
	}
	yes, no := true, false
	_, err = w.svc.Note(w.t.Context(), w.tenant, w.helper, bottool.Report{Tool: tool.ID, At: v.Connected.UpdatedAt, State: bottool.StateOK, Count: 3, Actions: []bottool.Action{
		{Name: "list_issues", Reads: true}, {Name: "create_issue", Destroys: &no}, {Name: "delete_issue", Destroys: &yes},
	}})
	w.ok(err)
	return tool
}

func (w *world) ask(tool bottool.Tool, action, with string) error {
	return w.svc.Ask(w.t.Context(), w.tenant, w.ann, w.helper, bottool.Ask{Tool: tool.ID, Room: w.room, Message: w.said, Action: action, Arguments: json.RawMessage(with)})
}

func (w *world) asked(want int) []bottool.CallView {
	w.t.Helper()
	got, err := w.svc.Asked(w.t.Context(), w.tenant, w.ann)
	w.ok(err)
	if len(got) != want {
		w.t.Fatalf("%d wait, want %d: %+v", len(got), want, got)
	}
	return got
}

func (w *world) decide(id identity.BotToolCallID, d bottool.Decision) error {
	return w.svc.Decide(w.t.Context(), w.tenant, w.ann, id, d)
}

func (w *world) pass(d time.Duration) {
	w.clock.Lock()
	defer w.clock.Unlock()
	w.now = w.now.Add(d)
}

func TestWhatIsApprovedIsDoneOnce(t *testing.T) {
	w := newWorld(t)
	tool := w.linear()
	w.ok(w.ask(tool, "create_issue", `{"title":"Broken"}`))
	w.ok(w.ask(tool, "create_issue", ` {"title": "Broken"}`)) // the same again
	before := w.kit()
	if len(before.Calls) != 0 {
		t.Fatalf("the bot is told of what nobody decided: %+v", before.Calls)
	}
	one := w.asked(1)[0]
	if one.Name != "Helper" || one.Title != "Linear" || one.Kind != bottool.KindChange || !one.Always || string(one.Arguments) != `{"title":"Broken"}` {
		t.Fatalf("its owner sees %+v", one)
	}
	w.is(w.svc.Start(t.Context(), w.tenant, w.helper, one.ID), errx.TypeNotFound)
	w.is(w.svc.Decide(t.Context(), w.tenant, identity.NewUserID(), one.ID, bottool.Decision{Approve: true}), errx.TypeNotFound)
	w.ok(w.decide(one.ID, bottool.Decision{Approve: true}))
	w.is(w.decide(one.ID, bottool.Decision{}), errx.TypeNotFound)
	w.asked(0)
	kit := w.kit()
	if len(kit.Calls) != 1 || kit.Calls[0].State != bottool.CallApproved || kit.Mark() == before.Mark() {
		t.Fatalf("the bot is told %+v", kit.Calls)
	}
	w.is(w.svc.End(t.Context(), w.tenant, w.helper, one.ID), errx.TypeNotFound)
	w.ok(w.svc.Start(t.Context(), w.tenant, w.helper, one.ID))
	w.is(w.svc.Start(t.Context(), w.tenant, w.helper, one.ID), errx.TypeNotFound)
	if k := w.kit(); len(k.Calls) != 0 { // it may be another one of the same bot that does it
		t.Fatalf("what is being done is told: %+v", k.Calls)
	}
	w.pass(7 * time.Minute)
	if k := w.kit(); len(k.Calls) != 1 || k.Calls[0].State != bottool.CallRunning {
		t.Fatalf("what was cut is not told: %+v", k.Calls)
	}
	w.ok(w.svc.End(t.Context(), w.tenant, w.helper, one.ID))
	if k := w.kit(); len(k.Calls) != 0 {
		t.Fatalf("it is still there: %+v", k.Calls)
	}
	// Its rules are the same: the next one is asked too.
	w.ok(w.ask(tool, "create_issue", `{"title":"Broken"}`))
	w.asked(1)
}

func TestNoIsHeardOnlyWithAReason(t *testing.T) {
	w := newWorld(t)
	tool := w.linear()
	w.ok(w.ask(tool, "create_issue", `{"n":1}`))
	w.ok(w.ask(tool, "create_issue", `{"n":2}`))
	both := w.asked(2)
	w.ok(w.decide(both[0].ID, bottool.Decision{}))
	w.ok(w.decide(both[1].ID, bottool.Decision{Reason: " Not in this team. "}))
	k := w.kit()
	if len(k.Calls) != 1 || k.Calls[0].State != bottool.CallRefused || k.Calls[0].Reason != "Not in this team." {
		t.Fatalf("the bot is told %+v", k.Calls)
	}
	w.is(w.svc.Start(t.Context(), w.tenant, w.helper, both[1].ID), errx.TypeNotFound)
	w.ok(w.svc.End(t.Context(), w.tenant, w.helper, both[1].ID))
}

func TestNotToAskAgain(t *testing.T) {
	w := newWorld(t)
	tool := w.linear()
	w.ok(w.ask(tool, "create_issue", `{}`))
	w.ok(w.ask(tool, "delete_issue", `{}`))
	both := w.asked(2)
	if both[1].Kind != bottool.KindDelete || both[1].Always {
		t.Fatalf("what takes away is %+v", both[1])
	}
	w.is(w.decide(both[1].ID, bottool.Decision{Approve: true, Always: true}), errx.TypeValidation)
	w.asked(2)
	w.is(w.decide(both[0].ID, bottool.Decision{Always: true}), errx.TypeValidation)
	at := w.kit().Items[0].At
	w.ok(w.decide(both[0].ID, bottool.Decision{Approve: true, Always: true}))
	k := w.kit()
	if k.Items[0].Rules.Actions["create_issue"] != bottool.PermitFree || !k.Items[0].At.Equal(at) {
		t.Fatalf("the bot may %+v", k.Items[0])
	}
}

func TestRulesChange(t *testing.T) {
	w := newWorld(t)
	tool := w.linear()
	rule := func(r bottool.Ruling) error {
		_, err := w.svc.Rule(t.Context(), w.tenant, w.ann, w.helper, tool.ID, r)
		return err
	}
	w.ok(w.ask(tool, "create_issue", `{}`))
	w.is(rule(bottool.Ruling{Mode: "maybe"}), errx.TypeValidation)
	before := w.kit()
	w.ok(rule(bottool.Ruling{Mode: bottool.ModeRead}))
	w.asked(0) // it is not possible any more
	after := w.kit()
	if after.Mark() == before.Mark() || !after.Items[0].At.Equal(before.Items[0].At) || after.Items[0].Rules.Changes != bottool.PermitNever {
		t.Fatalf("the bot has %+v", after.Items[0])
	}
	w.is(w.ask(tool, "create_issue", `{}`), errx.TypeAuthorization)
	// A key that is written again leaves the rules, and a mode changes them.
	_, err := w.svc.Connect(t.Context(), w.tenant, w.ann, w.helper, tool.ID, key("k2"))
	w.ok(err)
	if k := w.kit(); k.Items[0].Rules.Changes != bottool.PermitNever {
		t.Fatalf("a new key gives %+v", k.Items[0].Rules)
	}
	other := w.add("deepwiki")
	_, err = w.svc.Rule(t.Context(), w.tenant, w.ann, w.helper, other.ID, bottool.Ruling{Mode: bottool.ModeFree})
	w.is(err, errx.TypeNotFound)
	w.is(w.ask(other, "ask_question", `{}`), errx.TypeNotFound)
}

// Each change says only what it changes, so two pages do not undo each other.
func TestExceptionsChangeOneByOne(t *testing.T) {
	w := newWorld(t)
	tool := w.linear()
	free, never := bottool.PermitFree, bottool.PermitNever
	for i, tc := range []struct {
		change map[string]*bottool.Permit
		want   map[string]bottool.Permit
	}{
		{map[string]*bottool.Permit{"create_issue": &free}, map[string]bottool.Permit{"create_issue": free}},
		{map[string]*bottool.Permit{"delete_issue": &never}, map[string]bottool.Permit{"create_issue": free, "delete_issue": never}},
		{map[string]*bottool.Permit{"create_issue": nil}, map[string]bottool.Permit{"delete_issue": never}},
	} {
		v, err := w.svc.Rule(t.Context(), w.tenant, w.ann, w.helper, tool.ID, bottool.Ruling{Exceptions: tc.change})
		w.ok(err)
		if r := v.Connected.Rules; r.Mode != bottool.ModeAsk || !maps.Equal(r.Exceptions, tc.want) {
			t.Errorf("%d: %+v", i, r)
		}
	}
}

func TestAModeGivenWithTheAccessCounts(t *testing.T) {
	w := newWorld(t)
	tool := w.linear()
	w.ok(w.ask(tool, "create_issue", `{}`))
	w.asked(1)
	_, err := w.svc.Connect(t.Context(), w.tenant, w.ann, w.helper, tool.ID, bottool.Connect{Mode: bottool.ModeRead})
	w.ok(err)
	w.asked(0)
}

func TestWhatABotAskedGoesWhenItLeavesTheRoom(t *testing.T) {
	w := newWorld(t)
	tool := w.linear()
	w.ok(w.ask(tool, "create_issue", `{}`))
	w.ok(w.svc.ForgetRoom(t.Context(), w.tenant, identity.NewRoomID(), w.helper))
	w.asked(1)
	w.ok(w.svc.ForgetRoom(t.Context(), w.tenant, w.room, w.helper))
	w.asked(0)
}

func TestARequestEndsByItself(t *testing.T) {
	w := newWorld(t)
	tool := w.linear()
	w.ok(w.ask(tool, "create_issue", `{"n":1}`))
	w.ok(w.ask(tool, "create_issue", `{"n":2}`))
	both := w.asked(2)
	w.ok(w.decide(both[0].ID, bottool.Decision{Approve: true}))
	w.pass(bottool.DecideIn + time.Minute)
	w.asked(0)
	w.is(w.decide(both[1].ID, bottool.Decision{Approve: true}), errx.TypeNotFound)
	w.is(w.svc.Start(t.Context(), w.tenant, w.helper, both[0].ID), errx.TypeNotFound)
	if k := w.kit(); len(k.Calls) != 0 {
		t.Fatalf("the bot is told %+v", k.Calls)
	}
}

// A bot whose program knows no rules would do anything.
func TestABotWithoutRulesIsGivenWhatHasNone(t *testing.T) {
	w := newWorld(t)
	tool := w.linear()
	old := func() bottool.Kit {
		t.Helper()
		k, err := w.svc.Kit(t.Context(), w.tenant, w.helper, false)
		w.ok(err)
		return k
	}
	state := func() bottool.State {
		t.Helper()
		all, err := w.svc.Of(t.Context(), w.tenant, w.ann, w.helper)
		w.ok(err)
		return all[0].Connected.State
	}
	if k := old(); len(k.Items) != 0 || !k.News || state() != bottool.StateOutdated {
		t.Fatalf("it has %+v, and is %s", k, state())
	}
	if old().News {
		t.Error("it is news again")
	}
	_, err := w.svc.Rule(t.Context(), w.tenant, w.ann, w.helper, tool.ID, bottool.Ruling{Mode: bottool.ModeFree})
	w.ok(err)
	if k := old(); len(k.Items) != 1 {
		t.Fatalf("it has %+v", k)
	}
}

func TestWhatWaitsGoesWithWhoDecides(t *testing.T) {
	w := newWorld(t)
	tool := w.add("deepwiki") // without a key of ann, it stays
	_, err := w.svc.Connect(t.Context(), w.tenant, w.ann, w.helper, tool.ID, bottool.Connect{})
	w.ok(err)
	w.ok(w.ask(tool, "write", `{}`))
	one := w.asked(1)[0]
	bob := identity.NewUserID()
	w.bots.all[0].Owner = bob
	w.asked(0)
	w.is(w.decide(one.ID, bottool.Decision{Approve: true}), errx.TypeNotFound)
	w.ok(w.svc.ForgetKeys(t.Context(), w.tenant, w.ann, w.helper))
	w.bots.all[0].Owner = w.ann
	w.asked(0)
	if k := w.kit(); len(k.Items) != 1 {
		t.Fatalf("its tool went too: %+v", k)
	}
}
