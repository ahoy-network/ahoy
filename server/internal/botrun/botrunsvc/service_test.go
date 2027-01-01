package botrunsvc_test

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/botpack/adapters/botpackmem"
	"github.com/ahoy-network/ahoy/server/internal/botpack/adapters/botpackprograms"
	"github.com/ahoy-network/ahoy/server/internal/botpack/botpacksvc"
	"github.com/ahoy-network/ahoy/server/internal/botpack/botpacktest"
	"github.com/ahoy-network/ahoy/server/internal/botrun"
	"github.com/ahoy-network/ahoy/server/internal/botrun/adapters/botrunmem"
	"github.com/ahoy-network/ahoy/server/internal/botrun/botrunsvc"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/live"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacemem"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacesvc"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey"
)

const manifest = `{version: 1, name: Browser, scale: {conversations: {default: 2, max: 4}, environments: {default: 1, max: 3}}, size: {memory: 512m, cpu: 0.5}, settings: [
	{id: prompt, name: P, type: text, file: AGENTS.md},
	{id: tone, name: T, type: text, env: TONE},
	{id: key, name: K, type: secret, env: API_KEY, required: true}]}`

type notices struct{ to []identity.UserID }

func (n *notices) Announce(_ context.Context, x live.Notice) error {
	n.to = append(n.to, x.Users...)
	return nil
}

// keys makes the keys of the bots, and remembers which ones work.
type keys struct {
	good   map[identity.WorkspaceKeyID]workspacekey.Share
	issued int
	fail   error // of revoking
}

func (k *keys) Issue(_ context.Context, _ botpack.Program, share workspacekey.Share) (identity.WorkspaceKeyID, string, error) {
	k.issued++
	id := identity.NewWorkspaceKeyID()
	k.good[id] = share
	return id, "ahk_" + id.String(), nil
}

func (k *keys) Revoke(_ context.Context, _ botpack.Program, id identity.WorkspaceKeyID) error {
	if k.fail != nil {
		return k.fail
	}
	delete(k.good, id)
	return nil
}

type world struct {
	t          *testing.T
	ctx        context.Context
	svc        *botrunsvc.Service
	packs      *botpacksvc.Service
	bots       *workspacesvc.Service
	connectors *botpacktest.Connectors
	keys       *keys
	heard      *notices
	tenant     identity.TenantID
	ann, bob   identity.UserID
	bot        identity.ProgramID
	pack       identity.BotPackageID
	runner     botrun.Runner
}

func newWorld(t *testing.T) *world {
	t.Helper()
	quiet := &eventtest.Recorder{}
	w := &world{t: t, ctx: t.Context(), connectors: &botpacktest.Connectors{}, keys: &keys{good: map[identity.WorkspaceKeyID]workspacekey.Share{}}, heard: &notices{}, tenant: identity.NewTenantID(), ann: identity.NewUserID(), bob: identity.NewUserID()}
	w.bots = workspacesvc.New(workspacemem.New(), platformoss.UnlimitedPlans{}, txn.Inline{}, &eventtest.Recorder{})
	programs := botpackprograms.New(w.bots, w.connectors)
	w.packs = botpacksvc.New(botpackmem.New(), programs, txn.Inline{}, quiet)
	w.svc = botrunsvc.New(botrunsvc.Deps{Repository: botrunmem.New(), Programs: programs, Packages: w.packs, Keys: w.keys, Notices: w.heard, Tx: txn.Inline{}, Events: quiet})
	made, err := w.bots.Create(w.ctx, w.tenant, w.ann, workspace.Create{Handle: "browser", Name: "Browser", Visibility: workspace.VisibilityTeam, Bot: true})
	w.ok(err)
	w.bot = identity.ProgramOf(made.ID)
	w.install()
	issued, err := w.svc.AddRunner(w.ctx, w.tenant, w.bob, botrun.Name{Name: " Machine "})
	w.ok(err)
	w.runner, err = w.svc.Authenticate(w.ctx, issued.Secret)
	w.ok(err)
	return w
}

func (w *world) ok(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) refused(what string, err error, want errx.Type) {
	w.t.Helper()
	var e *errx.Error
	if !errx.As(err, &e) || e.Type != want {
		w.t.Errorf("%s: got %v, want %v", what, err, want)
	}
}

func (w *world) install() {
	w.t.Helper()
	var raw bytes.Buffer
	z := zip.NewWriter(&raw)
	for _, f := range [][2]string{{"bot.yaml", manifest}, {"Dockerfile", "FROM scratch"}, {"AGENTS.md", "Be brief"}} {
		out, err := z.Create("browser/" + f[0])
		w.ok(err)
		_, err = out.Write([]byte(f[1]))
		w.ok(err)
	}
	w.ok(z.Close())
	p, err := w.packs.Start(w.ctx, w.tenant, w.ann, botpack.Upload{Size: int64(raw.Len())})
	w.ok(err)
	_, err = w.packs.Append(w.ctx, w.tenant, w.ann, p.ID, botpack.Part{Data: raw.Bytes()})
	w.ok(err)
	_, err = w.packs.Install(w.ctx, w.tenant, w.ann, w.bot, p.ID)
	w.ok(err)
	w.pack = p.ID
}

func (w *world) set(id, value string) {
	w.t.Helper()
	_, err := w.packs.Configure(w.ctx, w.tenant, w.ann, w.bot, botpack.Configure{Values: map[string]*string{id: &value}})
	w.ok(err)
}

func (w *world) ask(a botrun.Action) botrun.Status {
	w.t.Helper()
	s, err := w.svc.Ask(w.ctx, w.tenant, w.ann, w.bot, botrun.Ask{Action: a})
	w.ok(err)
	return s
}

func (w *world) work(mark string) botrun.Work {
	w.t.Helper()
	got, err := w.svc.Work(w.ctx, w.runner, botrun.Machine{Version: "1"}, mark, time.Millisecond)
	w.ok(err)
	return got
}

func TestABotIsTurnedOnByWhoeverIsInCharge(t *testing.T) {
	w := newWorld(t)
	on := botrun.Ask{Action: botrun.ActionOn}
	_, err := w.svc.Ask(w.ctx, w.tenant, w.ann, w.bot, on)
	w.refused("without its key", err, errx.TypeBusiness)
	w.set("key", "s3cret")
	for name, who := range map[string]identity.UserID{"someone else": w.bob} {
		_, err = w.svc.Ask(w.ctx, w.tenant, who, w.bot, on)
		w.refused(name, err, errx.TypeNotFound)
		_, err = w.svc.Get(w.ctx, w.tenant, who, w.bot)
		w.refused(name+" looks", err, errx.TypeNotFound)
		_, err = w.svc.Log(w.ctx, w.tenant, who, w.bot)
		w.refused(name+" reads the log", err, errx.TypeNotFound)
	}
	before := w.work("")
	if len(before.Bots) != 0 {
		t.Fatalf("nobody turned it on: %+v", before)
	}
	if s := w.ask(botrun.ActionOn); !s.Run.On || s.Current || s.Runner != botrun.RunnerOnline {
		t.Errorf("got %+v", s)
	}
	got := w.work(before.Mark)
	want := []botrun.Desired{{Program: w.bot, Handle: "browser", On: true, Package: w.pack, Revision: 2, Environments: 1, Conversations: 2, Places: []map[string]string{{}}, MemoryMB: 512, CPU: 0.5,
		Env: map[string]string{"API_KEY": "s3cret", "AHOY_WHILE_WORKING": "steer"}, Files: map[string]string{"AGENTS.md": "Be brief"}}}
	if !reflect.DeepEqual(got.Bots, want) {
		t.Errorf("\n got %+v\nwant %+v", got.Bots, want)
	}
	if again := w.work(got.Mark); again.Mark != got.Mark || again.Bots != nil {
		t.Errorf("nothing changed: %+v", again)
	}

	// Whoever administers the server only turns it off.
	w.ok(w.svc.TurnOff(w.ctx, w.tenant, w.bob, w.bot))
	if off := w.work(got.Mark); len(off.Bots) != 1 || off.Bots[0].On || off.Bots[0].Env != nil {
		t.Errorf("got %+v", off.Bots)
	}
}

func TestWithoutARunnerNothingIsTurnedOn(t *testing.T) {
	w := newWorld(t)
	w.set("key", "x")
	w.ok(w.svc.RemoveRunner(w.ctx, w.tenant, w.bob, w.runner.ID))
	_, err := w.svc.Ask(w.ctx, w.tenant, w.ann, w.bot, botrun.Ask{Action: botrun.ActionOn})
	w.refused("nowhere to run", err, errx.TypeBusiness)
}

func TestTheKeyThatARunnerHadStopsWorking(t *testing.T) {
	w := newWorld(t)
	w.set("key", "x")
	w.ask(botrun.ActionOn)
	first, err := w.svc.ChangeRunnerKey(w.ctx, w.tenant, w.bob, w.runner.ID)
	w.ok(err)
	second, err := w.svc.ChangeRunnerKey(w.ctx, w.tenant, w.bob, w.runner.ID)
	w.ok(err)
	_, err = w.svc.Authenticate(w.ctx, first.Secret)
	w.refused("the one before", err, errx.TypeAuthorization)
	w.runner, err = w.svc.Authenticate(w.ctx, second.Secret)
	w.ok(err)
	if got := w.work("").Bots; len(got) != 1 || !got[0].On {
		t.Errorf("its bots stay with it: %+v", got)
	}
	_, err = w.svc.ChangeRunnerKey(w.ctx, identity.NewTenantID(), w.bob, w.runner.ID)
	w.refused("of another team", err, errx.TypeNotFound)
}

// another lets in another runner, and returns it as it calls.
func (w *world) another(name string) botrun.Runner {
	w.t.Helper()
	issued, err := w.svc.AddRunner(w.ctx, w.tenant, w.bob, botrun.Name{Name: name})
	w.ok(err)
	r, err := w.svc.Authenticate(w.ctx, issued.Secret)
	w.ok(err)
	return r
}

func (w *world) workOf(r botrun.Runner) []botrun.Desired {
	w.t.Helper()
	got, err := w.svc.Work(w.ctx, r, botrun.Machine{}, "", time.Millisecond)
	w.ok(err)
	return got.Bots
}

func TestMachinesHaveDifferentNames(t *testing.T) {
	w := newWorld(t)
	_, err := w.svc.AddRunner(w.ctx, w.tenant, w.bob, botrun.Name{Name: "machine"})
	w.refused("taken", err, errx.TypeConflict)
	other := w.another("Other")
	_, err = w.svc.RenameRunner(w.ctx, w.tenant, w.bob, other.ID, botrun.Name{Name: "MACHINE"})
	w.refused("taken", err, errx.TypeConflict)
	_, err = w.svc.RenameRunner(w.ctx, w.tenant, w.bob, other.ID, botrun.Name{Name: "OTHER"})
	w.ok(err)
	_, err = w.svc.RenameRunner(w.ctx, w.tenant, w.bob, identity.NewBotRunnerID(), botrun.Name{Name: "x"})
	w.refused("not there", err, errx.TypeNotFound)
	all, err := w.svc.Runners(w.ctx, w.tenant)
	w.ok(err)
	if len(all) != 2 {
		t.Errorf("got %+v", all)
	}
}

func TestWithSeveralMachinesSomeoneChooses(t *testing.T) {
	w := newWorld(t)
	w.set("key", "x")
	other := w.another("Other")
	_, err := w.svc.Ask(w.ctx, w.tenant, w.ann, w.bot, botrun.Ask{Action: botrun.ActionOn})
	w.refused("not chosen", err, errx.TypeBusiness)
	if s, err := w.svc.Get(w.ctx, w.tenant, w.ann, w.bot); err != nil || s.Runner != botrun.RunnerUnchosen {
		t.Errorf("got %+v, %v", s, err)
	}
	if all, err := w.svc.All(w.ctx, w.tenant); err != nil || len(all) != 1 || !all[0].Run.Runner.IsZero() {
		t.Errorf("whoever chooses has to see it: %+v, %v", all, err)
	}
	w.refused("not there", w.svc.Move(w.ctx, w.tenant, w.bob, w.bot, identity.NewBotRunnerID()), errx.TypeNotFound)
	w.ok(w.svc.Move(w.ctx, w.tenant, w.bob, w.bot, other.ID))
	w.ask(botrun.ActionOn)
	if got := w.workOf(other); len(got) != 1 || !got[0].On || got[0].Wipes != 0 {
		t.Errorf("got %+v", got)
	}
	if got := w.workOf(w.runner); len(got) != 0 {
		t.Errorf("the other machine was told of it: %+v", got)
	}
}

func TestABotMovesToAnotherMachine(t *testing.T) {
	w := newWorld(t)
	w.set("key", "x")
	w.ask(botrun.ActionOn)
	_, err := w.svc.Key(w.ctx, w.runner, w.bot, 1)
	w.ok(err)
	w.ok(w.svc.Report(w.ctx, w.runner, w.bot, botrun.Report{State: botrun.StateRunning, Serving: true, Revision: 2}))
	other := w.another("Other")
	for range 2 {
		w.ok(w.svc.Move(w.ctx, w.tenant, w.bob, w.bot, other.ID))
	}
	if len(w.keys.good) != 0 {
		t.Error("it can still answer from the machine it left")
	}
	if got := w.workOf(w.runner); len(got) != 1 || !got[0].Gone || got[0].On || got[0].Env != nil {
		t.Errorf("the one it left has to delete it, and gets no secret: %+v", got)
	}
	there := w.workOf(other)
	if len(there) != 1 || !there[0].On || there[0].Wipes != 1 || there[0].Wiped != 0 {
		t.Errorf("got %+v", there)
	}
	_, err = w.svc.Key(w.ctx, w.runner, w.bot, 1)
	w.refused("a key where it was", err, errx.TypeConflict)
	_, err = w.svc.Package(w.ctx, w.runner, w.bot, w.pack)
	w.refused("its package where it was", err, errx.TypeNotFound)
	_, err = w.svc.Key(w.ctx, other, w.bot, 1)
	w.ok(err)

	// What the one it left says of it is no longer how it is.
	w.ok(w.svc.Report(w.ctx, w.runner, w.bot, botrun.Report{State: botrun.StateFailed}))
	w.ok(w.svc.Report(w.ctx, w.runner, w.bot, botrun.Report{State: botrun.StateStopped, Gone: true}))
	if s, err := w.svc.Get(w.ctx, w.tenant, w.ann, w.bot); err != nil || s.Run.Report.State != "" || !s.Run.On {
		t.Errorf("got %+v, %v", s, err)
	}
	if got := w.workOf(w.runner); len(got) != 0 {
		t.Errorf("it is done there: %+v", got)
	}
	if got := w.workOf(other); len(got) != 1 {
		t.Errorf("got %+v", got)
	}
}

func TestAMoveThatCouldNotRevokeTheKeysIsFinishedByAskingAgain(t *testing.T) {
	w := newWorld(t)
	w.set("key", "x")
	w.ask(botrun.ActionOn)
	_, err := w.svc.Key(w.ctx, w.runner, w.bot, 1)
	w.ok(err)
	other := w.another("Other")
	w.keys.fail = errx.Internal("no")
	w.refused("not finished", w.svc.Move(w.ctx, w.tenant, w.bob, w.bot, other.ID), errx.TypeInternal)
	w.keys.fail = nil
	w.ok(w.svc.Move(w.ctx, w.tenant, w.bob, w.bot, other.ID))
	if len(w.keys.good) != 0 {
		t.Error("it can still answer from the machine it left")
	}
	w.ok(w.svc.Report(w.ctx, other, w.bot, botrun.Report{State: botrun.StateStopped, Wipes: 1}))
	_, err = w.svc.Key(w.ctx, other, w.bot, 1)
	w.ok(err)
	w.ok(w.svc.Move(w.ctx, w.tenant, w.bob, w.bot, other.ID))
	if len(w.keys.good) != 1 {
		t.Error("asking again took the key of the new one")
	}
}

func TestABotThatComesBackHasNothingOfBefore(t *testing.T) {
	w := newWorld(t)
	w.set("key", "x")
	w.ask(botrun.ActionOn)
	other := w.another("Other")
	w.ok(w.svc.Move(w.ctx, w.tenant, w.bob, w.bot, other.ID))
	w.ok(w.svc.Move(w.ctx, w.tenant, w.bob, w.bot, w.runner.ID)) // before the first one deleted it
	if got := w.workOf(w.runner); len(got) != 1 || got[0].Gone || !got[0].On || got[0].Wipes != 2 || got[0].Wiped >= got[0].Wipes {
		t.Errorf("got %+v", got)
	}
	w.ok(w.svc.Report(w.ctx, w.runner, w.bot, botrun.Report{State: botrun.StateStopped, Gone: true})) // late, of the first time
	if got := w.workOf(w.runner); len(got) != 1 || got[0].Wiped >= got[0].Wipes {
		t.Errorf("what it had may still be there: %+v", got)
	}
}

func TestWhoWaitsWithTheKeyOfBeforeGetsNothing(t *testing.T) {
	w := newWorld(t)
	w.set("key", "x")
	mark := w.work("").Mark
	got := make(chan error, 1)
	go func() {
		_, err := w.svc.Work(w.ctx, w.runner, botrun.Machine{}, mark, 20*time.Second)
		got <- err
	}()
	time.Sleep(50 * time.Millisecond)
	_, err := w.svc.ChangeRunnerKey(w.ctx, w.tenant, w.bob, w.runner.ID)
	w.ok(err)
	w.ask(botrun.ActionOn)
	select {
	case err := <-got:
		w.refused("its key was changed", err, errx.TypeAuthorization)
	case <-time.After(10 * time.Second):
		t.Fatal("it goes on waiting")
	}
}

func TestADeletedBotIsForgottenOnceNoMachineHasIt(t *testing.T) {
	w := newWorld(t)
	w.set("key", "x")
	w.ask(botrun.ActionOn)
	other := w.another("Other")
	w.ok(w.svc.Move(w.ctx, w.tenant, w.bob, w.bot, other.ID))
	w.ok(w.bots.Delete(w.ctx, w.tenant, w.ann, identity.WorkspaceOf(w.bot)))
	gone := botrun.Report{State: botrun.StateStopped, Gone: true}
	w.ok(w.svc.Report(w.ctx, other, w.bot, gone))
	if got := w.workOf(w.runner); len(got) != 1 || !got[0].Gone {
		t.Errorf("the first one still has it: %+v", got)
	}
	w.ok(w.svc.Report(w.ctx, w.runner, w.bot, gone))
	if got := w.workOf(w.runner); len(got) != 0 {
		t.Errorf("got %+v", got)
	}
}

func TestTheBotsOfARemovedMachineStop(t *testing.T) {
	w := newWorld(t)
	w.set("key", "x")
	w.ask(botrun.ActionOn)
	_, err := w.svc.Key(w.ctx, w.runner, w.bot, 1)
	w.ok(err)
	other := w.another("Other")
	w.ok(w.svc.RemoveRunner(w.ctx, w.tenant, w.bob, other.ID))
	if len(w.keys.good) != 1 || len(w.workOf(w.runner)) != 1 {
		t.Error("it was of the other machine")
	}
	w.ok(w.svc.RemoveRunner(w.ctx, identity.NewTenantID(), w.bob, w.runner.ID))
	for range 2 {
		w.ok(w.svc.RemoveRunner(w.ctx, w.tenant, w.bob, w.runner.ID))
	}
	if len(w.keys.good) != 0 {
		t.Error("its bot can still answer from there")
	}
	s, err := w.svc.Get(w.ctx, w.tenant, w.ann, w.bot)
	w.ok(err)
	if s.Run.On || s.Runner != botrun.RunnerNone || !s.Current {
		t.Errorf("got %+v", s)
	}
	next := w.another("Next")
	w.ask(botrun.ActionOn)
	if got := w.workOf(next); len(got) != 1 || !got[0].On {
		t.Errorf("the only machine there is takes it: %+v", got)
	}
}

func TestARunnerHearsWhatChangesWhileItWaits(t *testing.T) {
	w := newWorld(t)
	w.set("key", "x")
	mark := w.work("").Mark
	got := make(chan botrun.Work, 1)
	go func() {
		x, _ := w.svc.Work(w.ctx, w.runner, botrun.Machine{}, mark, 20*time.Second)
		got <- x
	}()
	w.ask(botrun.ActionOn)
	select {
	case x := <-got:
		if len(x.Bots) != 1 || !x.Bots[0].On {
			t.Errorf("got %+v", x)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("it was not told")
	}
}

func TestABotThatLosesASettingItNeedsStops(t *testing.T) {
	w := newWorld(t)
	w.set("key", "x")
	w.ask(botrun.ActionOn)
	w.set("key", "")
	if got := w.work("").Bots; len(got) != 1 || got[0].On {
		t.Errorf("got %+v", got)
	}
}

func TestAReportIsSeenByItsOwner(t *testing.T) {
	w := newWorld(t)
	w.set("key", "x")
	w.ask(botrun.ActionOn)
	w.heard.to = nil
	w.ok(w.svc.Report(w.ctx, w.runner, w.bot, botrun.Report{State: botrun.StateRunning, Serving: true, Revision: 2}))
	s, err := w.svc.Get(w.ctx, w.tenant, w.ann, w.bot)
	w.ok(err)
	if s.Run.Report.State != botrun.StateRunning || !s.Current || !reflect.DeepEqual(w.heard.to, []identity.UserID{w.ann}) {
		t.Errorf("got %+v, told %v", s, w.heard.to)
	}
	w.refused("nonsense", w.svc.Report(w.ctx, w.runner, w.bot, botrun.Report{State: "odd"}), errx.TypeValidation)
	w.ok(w.svc.Report(w.ctx, w.runner, identity.ProgramOf(identity.NewWorkspaceID()), botrun.Report{State: botrun.StateStopped}))
	if w.ask(botrun.ActionRestart).Current {
		t.Error("it has to restart first")
	}
}

func TestOnlyTheLastKeyOfABotWorks(t *testing.T) {
	w := newWorld(t)
	w.set("key", "x")
	_, err := w.svc.Key(w.ctx, w.runner, w.bot, 1)
	w.refused("off", err, errx.TypeConflict)
	if len(w.keys.good) != 0 {
		t.Error("a key was left")
	}
	w.ask(botrun.ActionOn)
	for range 2 {
		secret, err := w.svc.Key(w.ctx, w.runner, w.bot, 1)
		w.ok(err)
		if len(w.keys.good) != 1 {
			t.Fatalf("%d keys work", len(w.keys.good))
		}
		for id := range w.keys.good {
			if secret != "ahk_"+id.String() {
				t.Error("the one that works is another")
			}
		}
	}
}

func TestEachEnvironmentHasItsKey(t *testing.T) {
	w := newWorld(t)
	w.set("key", "x")
	w.ask(botrun.ActionOn)
	scale := func(n int) {
		_, err := w.packs.Configure(w.ctx, w.tenant, w.ann, w.bot, botpack.Configure{Environments: &n})
		w.ok(err)
	}
	key := func(place int) {
		_, err := w.svc.Key(w.ctx, w.runner, w.bot, place)
		w.ok(err)
	}
	places := func() []int {
		out := []int{}
		for _, s := range w.keys.good {
			out = append(out, s.Place)
		}
		slices.Sort(out)
		return out
	}
	scale(3)
	if got := w.work("").Bots; got[0].Environments != 3 {
		t.Errorf("got %+v", got)
	}
	for _, n := range []int{3, 1, 2, 2} { // in any order, and again
		key(n)
	}
	for _, s := range w.keys.good {
		if s.Places != 3 || s.AtOnce != 2 {
			t.Errorf("got %+v", s)
		}
	}
	if got := places(); !slices.Equal(got, []int{1, 2, 3}) {
		t.Errorf("keys of %v", got)
	}
	_, err := w.svc.Key(w.ctx, w.runner, w.bot, 4)
	w.refused("one there is not", err, errx.TypeConflict)
	scale(1)
	key(1)
	if got := places(); !slices.Equal(got, []int{0}) {
		t.Errorf("one alone shares nothing, got %v", got)
	}
}

func TestABotKeepsNothingOfWhoeverHadIt(t *testing.T) {
	w := newWorld(t)
	at := time.Now().UTC()
	w.ok(w.svc.Renew(w.ctx, w.tenant, w.bot, at))
	if got := w.work("").Bots; len(got) != 0 {
		t.Fatalf("one never turned on has nothing to delete: %+v", got)
	}
	w.set("key", "x")
	w.ask(botrun.ActionOn)
	before := w.work("").Bots[0]
	for range 2 { // the event may come twice
		w.ok(w.svc.Renew(w.ctx, w.tenant, w.bot, at))
	}
	after := w.work("").Bots[0]
	if after.Wipes != before.Wipes+1 || after.Restarts != before.Restarts+1 {
		t.Fatalf("once: %+v, was %+v", after, before)
	}
	w.ask(botrun.ActionOff)
	w.ok(w.svc.Renew(w.ctx, w.tenant, w.bot, at.Add(time.Second)))
	if off := w.work("").Bots[0]; off.Wipes != after.Wipes+1 || off.On {
		t.Fatalf("also when it is off: %+v", off)
	}
}

func TestNothingIsLeftOfADeletedBot(t *testing.T) {
	w := newWorld(t)
	w.set("key", "x")
	w.ask(botrun.ActionOn)
	w.ok(w.bots.Delete(w.ctx, w.tenant, w.ann, identity.WorkspaceOf(w.bot)))
	got := w.work("")
	if len(got.Bots) != 1 || !got.Bots[0].Gone || got.Bots[0].On {
		t.Fatalf("got %+v", got.Bots)
	}
	if all, err := w.svc.All(w.ctx, w.tenant); err != nil || len(all) != 0 {
		t.Errorf("listed %+v, %v", all, err)
	}
	w.ok(w.svc.Report(w.ctx, w.runner, w.bot, botrun.Report{State: botrun.StateRunning}))
	if len(w.work("").Bots) != 1 {
		t.Error("the runner had not deleted it yet")
	}
	w.ok(w.svc.Report(w.ctx, w.runner, w.bot, botrun.Report{State: botrun.StateStopped, Gone: true}))
	if left := w.work("").Bots; len(left) != 0 {
		t.Errorf("left %+v", left)
	}
}

func TestThePackageIsATarOfItsFolder(t *testing.T) {
	w := newWorld(t)
	w.set("key", "x")
	_, err := w.svc.Package(w.ctx, w.runner, w.bot, w.pack)
	w.refused("one that runs nowhere", err, errx.TypeNotFound)
	w.ask(botrun.ActionOn)
	raw, err := w.svc.Package(w.ctx, w.runner, w.bot, w.pack)
	w.ok(err)
	names := []string{}
	for in := tar.NewReader(raw); ; {
		h, err := in.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		w.ok(err)
		names = append(names, h.Name)
	}
	if want := []string{"AGENTS.md", "Dockerfile", "bot.yaml"}; !reflect.DeepEqual(names, want) {
		t.Errorf("got %v", names)
	}
	old := w.pack
	w.install()
	_, err = w.svc.Package(w.ctx, w.runner, w.bot, old)
	w.refused("one that was replaced", err, errx.TypeNotFound)
}

func TestTheLogGoesToWhoAsksForIt(t *testing.T) {
	w := newWorld(t)
	mark := w.work("").Mark
	type answer struct {
		text string
		err  error
	}
	got := make(chan answer, 2)
	for range 2 {
		go func() {
			text, err := w.svc.Log(w.ctx, w.tenant, w.ann, w.bot)
			got <- answer{text, err}
		}()
	}
	for answers := 0; answers < 2; {
		x, err := w.svc.Work(w.ctx, w.runner, botrun.Machine{}, mark, 5*time.Second)
		w.ok(err)
		for _, id := range x.Logs {
			w.ok(w.svc.PassLog(w.ctx, w.runner, id, botrun.Log{Text: "hello"}))
		}
		for more := true; more; {
			select {
			case a := <-got:
				if answers++; a.err != nil || a.text != "hello" {
					t.Errorf("got %+v", a)
				}
			case <-time.After(50 * time.Millisecond):
				more = false
			}
		}
	}
}
