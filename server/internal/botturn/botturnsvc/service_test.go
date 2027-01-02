package botturnsvc_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/botturn"
	"github.com/ahoy-network/ahoy/server/internal/botturn/adapters/botturnmem"
	"github.com/ahoy-network/ahoy/server/internal/botturn/botturnsvc"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

type bots struct {
	workspace.Queries
	all []workspace.Workspace
}

func (b *bots) Get(_ context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID) (workspace.Workspace, error) {
	for _, w := range b.all {
		if w.Tenant == tenant && w.Owner == owner && w.ID == id {
			return w, nil
		}
	}
	return workspace.Workspace{}, errx.NotFound("workspace not found")
}

func (b *bots) GetMany(_ context.Context, _ identity.TenantID, ids []identity.WorkspaceID) ([]workspace.Workspace, error) {
	return slices.DeleteFunc(slices.Clone(b.all), func(w workspace.Workspace) bool { return !slices.Contains(ids, w.ID) }), nil
}

type packages struct {
	botpack.Queries
	of map[identity.ProgramID]botpack.Setup
}

func (p packages) Of(_ context.Context, _ identity.TenantID, id identity.ProgramID) (botpack.Setup, error) {
	s, ok := p.of[id]
	if !ok {
		return s, errx.NotFound("this bot has no package")
	}
	return s, nil
}

type world struct {
	t             *testing.T
	svc           *botturnsvc.Service
	events        *eventtest.Recorder
	setups        map[identity.ProgramID]botpack.Setup
	now           time.Time
	tenant        identity.TenantID
	ann, bob      identity.UserID
	browser, tiny identity.WorkspaceID
}

func newWorld(t *testing.T) *world {
	w := &world{
		t: t, events: &eventtest.Recorder{}, now: time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC), tenant: identity.NewTenantID(),
		ann: identity.NewUserID(), bob: identity.NewUserID(), browser: identity.NewWorkspaceID(), tiny: identity.NewWorkspaceID(),
	}
	page := botpack.Page{ID: "screen", Port: 6080, Access: botpack.AccessOwner, Beside: botpack.Beside{Mode: botpack.BesideTurns, Turns: botpack.Turns{Minutes: 10, BotCanAsk: true}}}
	w.setups = map[identity.ProgramID]botpack.Setup{
		identity.ProgramOf(w.browser): {Environments: 2, Manifest: botpack.Manifest{Pages: []botpack.Page{page}}},
		identity.ProgramOf(w.tiny):    {Environments: 1},
	}
	w.svc = botturnsvc.New(botturnsvc.Deps{
		Repository: botturnmem.New(), Packages: packages{of: w.setups}, Tx: txn.Inline{}, Events: w.events,
		Workspaces: &bots{all: []workspace.Workspace{
			{ID: w.browser, Tenant: w.tenant, Owner: w.ann, Name: "Browser", Handle: "browser", Bot: true},
			{ID: w.tiny, Tenant: w.tenant, Owner: w.ann, Name: "Tiny", Bot: true},
		}},
	}).WithClock(func() time.Time { return w.now })
	return w
}

func (w *world) ok(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) is(err error, want errx.Type) {
	w.t.Helper()
	var e *errx.Error
	if !errx.As(err, &e) || e.Type != want {
		w.t.Fatalf("want %s, got %v", want, err)
	}
}

func (w *world) take(place int) botturn.Turn {
	w.t.Helper()
	got, err := w.svc.Take(w.t.Context(), w.tenant, w.ann, w.browser, place)
	w.ok(err)
	return got
}

func (w *world) give(note string) error {
	_, err := w.svc.Give(w.t.Context(), w.tenant, w.ann, w.browser, 1, botturn.Giving{Note: note})
	return err
}

func (w *world) stopped(run botturn.Run) error {
	return w.svc.Stopped(w.t.Context(), w.tenant, w.browser, 1, run)
}

func (w *world) bot(run botturn.Run) botturn.Standing {
	w.t.Helper()
	got, err := w.svc.Follow(w.t.Context(), w.tenant, w.browser, 1, run)
	w.ok(err)
	return got
}

func (w *world) asks(text string, thread identity.MessageID) error {
	return w.svc.Ask(w.t.Context(), w.tenant, w.browser, 1, botturn.NewAsk{Room: identity.RoomID{}, Message: identity.NewMessageID(), Thread: thread, Text: text})
}

func (w *world) asked() []botturn.AskView {
	w.t.Helper()
	got, err := w.svc.Asked(w.t.Context(), w.tenant, w.ann)
	w.ok(err)
	return got
}

func TestThePersonHasItOnceTheBotStopped(t *testing.T) {
	w := newWorld(t)
	if got := w.take(1); got.State != botturn.StateStopping {
		t.Fatalf("it has to stop first: %+v", got)
	}
	before := w.bot("a").Mark()
	if again := w.take(1); again.State != botturn.StateStopping || w.bot("a").Mark() != before {
		t.Fatal("asking again changes nothing")
	}
	w.ok(w.stopped("a"))
	w.ok(w.stopped("a"))
	got := w.bot("a")
	if got.State != botturn.StateTaken || !got.Until.Equal(w.now.Add(10*time.Minute)) || got.Mark() == before {
		t.Fatalf("%+v", got)
	}
	all, err := w.svc.Of(t.Context(), w.tenant, w.ann, w.browser)
	w.ok(err)
	if len(all) != 2 || all[0].State != botturn.StateTaken || all[1].State != botturn.StateBot {
		t.Fatalf("the other environment goes on: %+v", all)
	}

	w.now = w.now.Add(9 * time.Minute)
	more, err := w.svc.Extend(t.Context(), w.tenant, w.ann, w.browser, 1)
	w.ok(err)
	if !more.Until.Equal(w.now.Add(10 * time.Minute)) {
		t.Fatalf("%+v", more)
	}
	w.ok(w.give("  I signed in "))
	if got := w.bot("a"); got.State != botturn.StateBot || got.Ended != botturn.EndGiven || got.Note != "I signed in" {
		t.Fatalf("%+v", got)
	}
	w.is(w.give(""), errx.TypeConflict)
	w.is(w.stopped("a"), errx.TypeConflict)
	_, err = w.svc.Extend(t.Context(), w.tenant, w.ann, w.browser, 1)
	w.is(err, errx.TypeConflict)
}

func TestATurnEndsByItself(t *testing.T) {
	for name, c := range map[string]struct {
		stops bool
		after time.Duration
		run   botturn.Run
		want  botturn.End
	}{
		"the time is up":          {true, 10 * time.Minute, "a", botturn.EndTime},
		"the bot started again":   {true, time.Minute, "b", botturn.EndRestarted},
		"the bot does not answer": {false, botturn.StopIn, "a", botturn.EndUnstopped},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.take(1)
			if c.stops {
				w.ok(w.stopped("a"))
			}
			w.now = w.now.Add(c.after)
			if got := w.bot(c.run); got.State != botturn.StateBot || got.Ended != c.want {
				t.Fatalf("%+v", got)
			}
			if got := w.take(1); got.State != botturn.StateStopping || got.Ended != botturn.EndNone {
				t.Fatalf("it can be taken again: %+v", got)
			}
		})
	}
}

// What time ended is written also when what came next is refused.
func TestGivingBackTooLate(t *testing.T) {
	w := newWorld(t)
	w.take(1)
	w.ok(w.stopped("a"))
	before := w.bot("a").Mark()
	w.now = w.now.Add(11 * time.Minute)
	w.is(w.give("done"), errx.TypeConflict)
	if got := w.bot("a"); got.Ended != botturn.EndTime || got.Note != "" || got.Mark() == before {
		t.Fatalf("%+v", got)
	}
}

func TestTurningTheBotOffEndsIt(t *testing.T) {
	w := newWorld(t)
	w.ok(w.svc.End(t.Context(), w.tenant, w.browser))
	w.take(1)
	w.ok(w.stopped("a"))
	w.ok(w.svc.End(t.Context(), w.tenant, w.browser))
	if got := w.bot("a"); got.State != botturn.StateBot || got.Ended != botturn.EndRestarted {
		t.Fatalf("%+v", got)
	}
}

func TestWhoMayTakeIt(t *testing.T) {
	w, ctx := newWorld(t), t.Context()
	_, err := w.svc.Take(ctx, w.tenant, w.bob, w.browser, 1)
	w.is(err, errx.TypeNotFound)
	_, err = w.svc.Of(ctx, w.tenant, w.bob, w.browser)
	w.is(err, errx.TypeNotFound)
	_, err = w.svc.Take(ctx, w.tenant, w.ann, w.tiny, 1)
	w.is(err, errx.TypeNotFound)
	for _, place := range []int{0, 3} {
		_, err = w.svc.Take(ctx, w.tenant, w.ann, w.browser, place)
		w.is(err, errx.TypeNotFound)
	}
	got, err := w.svc.Follow(ctx, w.tenant, w.tiny, 1, "a")
	if w.ok(err); got.Has || got.BotCanAsk || got.State != botturn.StateBot {
		t.Fatalf("a bot without turns: %+v", got)
	}
}

func TestTheBotAsksForThePerson(t *testing.T) {
	w, ctx := newWorld(t), t.Context()
	thread := identity.NewMessageID()
	w.ok(w.asks("Sign in to the bank", thread))
	w.ok(w.asks("Write the code", thread)) // the same conversation has one
	w.ok(w.asks("Pay", identity.NewMessageID()))
	got := w.asked()
	if len(got) != 2 || got[0].Text != "Write the code" && got[1].Text != "Write the code" || got[0].Name != "Browser" {
		t.Fatalf("%+v", got)
	}
	if len(w.bot("a").Answers) != 0 {
		t.Fatal("nobody answered yet")
	}
	code := got[slices.IndexFunc(got, func(a botturn.AskView) bool { return a.Thread == thread })]
	w.is(w.svc.Reply(ctx, w.tenant, w.bob, code.ID, botturn.Reply{Done: true}), errx.TypeNotFound)
	w.ok(w.svc.Reply(ctx, w.tenant, w.ann, code.ID, botturn.Reply{Note: "Not now"}))
	w.is(w.svc.Reply(ctx, w.tenant, w.ann, code.ID, botturn.Reply{Done: true}), errx.TypeNotFound)
	said := w.bot("a").Answers
	if len(said) != 1 || said[0].Answer != botturn.AnswerNot || said[0].Note != "Not now" {
		t.Fatalf("%+v", said)
	}
	w.ok(w.svc.Heard(ctx, w.tenant, w.browser, said[0].ID))
	w.is(w.svc.Heard(ctx, w.tenant, w.browser, said[0].ID), errx.TypeNotFound)

	// Giving the turn back answers the rest, if they had it.
	w.take(1)
	w.ok(w.give(""))
	if len(w.asked()) != 1 {
		t.Fatal("they called it off before having it, so nothing was done")
	}
	w.take(1)
	w.ok(w.stopped("a"))
	w.ok(w.give("Paid"))
	if said := w.bot("a").Answers; len(w.asked()) != 0 || len(said) != 1 || said[0].Answer != botturn.AnswerDone || said[0].Note != "Paid" {
		t.Fatalf("%+v", said)
	}
}

func TestAnsweringGivesTheTurnBack(t *testing.T) {
	w := newWorld(t)
	w.ok(w.asks("Sign in", identity.MessageID{}))
	w.take(1)
	w.ok(w.stopped("a"))
	w.ok(w.svc.Reply(t.Context(), w.tenant, w.ann, w.asked()[0].ID, botturn.Reply{Done: true}))
	if got := w.bot("a"); got.State != botturn.StateBot || got.Ended != botturn.EndGiven || len(got.Answers) != 1 {
		t.Fatalf("%+v", got)
	}
}

func TestWhatABotMayNotAsk(t *testing.T) {
	w := newWorld(t)
	w.is(w.asks("  ", identity.MessageID{}), errx.TypeValidation)
	w.is(w.asks(strings.Repeat("a", 501), identity.MessageID{}), errx.TypeValidation)
	no, id := false, identity.ProgramOf(w.browser)
	s := w.setups[id]
	s.BotCanAsk = &no
	w.setups[id] = s
	if w.bot("a").BotCanAsk {
		t.Fatal("the person turned it off")
	}
	w.is(w.asks("Sign in", identity.MessageID{}), errx.TypeAuthorization)
}

func TestARequestIsForADay(t *testing.T) {
	w := newWorld(t)
	w.ok(w.asks("Sign in", identity.MessageID{}))
	id := w.asked()[0].ID
	w.now = w.now.Add(botturn.AnswerIn)
	if len(w.asked()) != 0 {
		t.Fatal("it makes no sense any more")
	}
	w.is(w.svc.Reply(t.Context(), w.tenant, w.ann, id, botturn.Reply{Done: true}), errx.TypeNotFound)
	// The conversation goes on without it.
	if got := w.bot("a").Answers; len(got) != 1 || got[0].Answer != botturn.AnswerLate {
		t.Fatalf("%+v", got)
	}
	w.ok(w.svc.Heard(t.Context(), w.tenant, w.browser, id))
	if got := w.bot("a").Answers; len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}

// A bot that was off when its person answered hears it all the same.
func TestAnAnswerWaitsForTheBot(t *testing.T) {
	w := newWorld(t)
	w.ok(w.asks("Sign in", identity.MessageID{}))
	w.now = w.now.Add(botturn.AnswerIn - time.Minute)
	w.ok(w.svc.Reply(t.Context(), w.tenant, w.ann, w.asked()[0].ID, botturn.Reply{Done: true}))
	w.now = w.now.Add(time.Hour)
	if got := w.bot("a").Answers; len(got) != 1 || got[0].Answer != botturn.AnswerDone {
		t.Fatalf("%+v", got)
	}
}
