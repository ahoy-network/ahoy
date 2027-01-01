package bottoolsvc_test

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/bottool/adapters/bottoolmem"
	"github.com/ahoy-network/ahoy/server/internal/bottool/bottoolsvc"
	"github.com/ahoy-network/ahoy/server/internal/bottool/bottooltest"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

// bots knows who is in charge of each.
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

// inTurn runs one transaction at a time, as the lock of the real repository does.
type inTurn struct{ one sync.Mutex }

func (r *inTurn) Do(ctx context.Context, run func(context.Context) error) error {
	r.one.Lock()
	defer r.one.Unlock()
	return run(ctx)
}

const redirect = "https://ahoy.test/auth/tools/callback"

type world struct {
	doors  *bottooltest.Doors
	clock  sync.Mutex
	t      *testing.T
	svc    *bottoolsvc.Service
	bots   *bots
	events *eventtest.Recorder
	now    time.Time
	tenant identity.TenantID
	ann    identity.UserID
	helper identity.WorkspaceID
	agent  identity.WorkspaceID
	room   identity.RoomID
	said   identity.MessageID
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, events: &eventtest.Recorder{}, now: time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC), tenant: identity.NewTenantID(), ann: identity.NewUserID(), helper: identity.NewWorkspaceID(), agent: identity.NewWorkspaceID(), room: identity.NewRoomID(), said: identity.NewMessageID()}
	w.bots = &bots{all: []workspace.Workspace{
		{ID: w.helper, Tenant: w.tenant, Owner: w.ann, Name: "Helper", Bot: true},
		{ID: w.agent, Tenant: w.tenant, Owner: w.ann, Name: "Laptop"},
	}}
	w.doors = &bottooltest.Doors{Realms: map[string]bottool.Realm{}, Lasts: time.Hour, Now: func() time.Time {
		w.clock.Lock()
		defer w.clock.Unlock()
		return w.now
	}}
	w.svc = bottoolsvc.New(bottoolsvc.Deps{Repository: bottoolmem.New(), Workspaces: w.bots, Tx: &inTurn{}, Events: w.events, Doors: w.doors, Redirect: redirect}).WithClock(func() time.Time {
		w.clock.Lock()
		defer w.clock.Unlock()
		w.now = w.now.Add(time.Second)
		return w.now
	})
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

func (w *world) add(known string) bottool.Tool {
	w.t.Helper()
	tool, err := w.svc.Add(w.t.Context(), w.tenant, w.ann, known)
	w.ok(err)
	return tool
}

func key(value string) bottool.Connect {
	return bottool.Connect{Values: map[string]*string{"authorization": &value}}
}

func (w *world) kit() bottool.Kit {
	w.t.Helper()
	k, err := w.svc.Kit(w.t.Context(), w.tenant, w.helper, true)
	w.ok(err)
	return k
}

func TestABotIsGivenATool(t *testing.T) {
	w := newWorld(t)
	github, deepwiki := w.add("github"), w.add("deepwiki")
	_, err := w.svc.Add(t.Context(), w.tenant, w.ann, "github")
	w.is(err, errx.TypeConflict)
	none := w.kit().Mark()

	_, err = w.svc.Connect(t.Context(), w.tenant, w.ann, w.helper, github.ID, bottool.Connect{})
	w.is(err, errx.TypeValidation) // it needs a key
	v, err := w.svc.Connect(t.Context(), w.tenant, w.ann, w.helper, github.ID, key(" ghp_1 "))
	w.ok(err)
	if f := v.Fields()[0]; f.Value != "" || !f.Chosen {
		t.Errorf("the page is told of the key %+v", f)
	}
	_, err = w.svc.Connect(t.Context(), w.tenant, w.ann, w.helper, deepwiki.ID, bottool.Connect{})
	w.ok(err)

	k := w.kit()
	if len(k.Items) != 2 || k.Mark() == none || k.Mark() != w.kit().Mark() {
		t.Fatalf("it has %+v", k)
	}
	i := slices.IndexFunc(k.Items, func(a bottool.Access) bool { return a.Tool == github.ID })
	if got := k.Items[i]; got.Headers["Authorization"] != "Bearer ghp_1" || got.Address != "https://api.githubcopilot.com/mcp/" {
		t.Errorf("it uses %+v", got)
	}

	// Its key stays when nothing is said of it, and goes when it is taken away.
	_, err = w.svc.Connect(t.Context(), w.tenant, w.ann, w.helper, github.ID, bottool.Connect{})
	w.ok(err)
	if again := w.kit(); again.Items[i].Headers["Authorization"] != "Bearer ghp_1" || again.Mark() == k.Mark() {
		t.Errorf("then it uses %+v", again.Items[i])
	}
	_, err = w.svc.Connect(t.Context(), w.tenant, w.ann, w.helper, github.ID, bottool.Connect{Values: map[string]*string{"authorization": nil}})
	w.is(err, errx.TypeValidation)
	_, err = w.svc.Connect(t.Context(), w.tenant, w.ann, w.helper, github.ID, bottool.Connect{Values: map[string]*string{"other": nil}})
	w.is(err, errx.TypeValidation)

	list, err := w.svc.List(t.Context(), w.tenant)
	w.ok(err)
	if len(list) != 2 || !slices.Equal(list[0].Bots, []string{"Helper"}) {
		t.Errorf("the server has %+v", list)
	}
	w.ok(w.svc.Disconnect(t.Context(), w.tenant, w.ann, w.helper, deepwiki.ID))
	w.is(w.svc.Disconnect(t.Context(), w.tenant, w.ann, w.helper, deepwiki.ID), errx.TypeNotFound)
	w.ok(w.svc.Remove(t.Context(), w.tenant, w.ann, github.ID))
	w.is(w.svc.Remove(t.Context(), w.tenant, w.ann, github.ID), errx.TypeNotFound)
	if k := w.kit(); len(k.Items) != 0 || k.Mark() != none {
		t.Errorf("it still has %+v", k)
	}
}

func TestOnlyWhoIsInChargeOfABotGivesItTools(t *testing.T) {
	w := newWorld(t)
	tool := w.add("deepwiki")
	for name, tc := range map[string]struct {
		tenant identity.TenantID
		who    identity.UserID
		to     identity.WorkspaceID
		want   errx.Type
	}{
		"someone else":  {w.tenant, identity.NewUserID(), w.helper, errx.TypeNotFound},
		"another team":  {identity.NewTenantID(), w.ann, w.helper, errx.TypeNotFound},
		"not to a bot":  {w.tenant, w.ann, w.agent, errx.TypeBusiness},
		"not to nobody": {w.tenant, w.ann, identity.NewWorkspaceID(), errx.TypeNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := w.svc.Connect(t.Context(), tc.tenant, tc.who, tc.to, tool.ID, bottool.Connect{})
			w.is(err, tc.want)
			_, err = w.svc.Of(t.Context(), tc.tenant, tc.who, tc.to)
			w.is(err, tc.want)
			w.is(w.svc.Disconnect(t.Context(), tc.tenant, tc.who, tc.to, tool.ID), tc.want)
		})
	}
	_, err := w.svc.Connect(t.Context(), w.tenant, w.ann, w.helper, identity.NewBotToolID(), bottool.Connect{})
	w.is(err, errx.TypeNotFound)
}

func TestABotTellsHowItWent(t *testing.T) {
	w := newWorld(t)
	tool := w.add("github")
	_, err := w.svc.Connect(t.Context(), w.tenant, w.ann, w.helper, tool.ID, key("one"))
	w.ok(err)
	at := w.kit().Items[0].At
	note := func(at time.Time, state bottool.State, count int, want bool) {
		t.Helper()
		news, err := w.svc.Note(t.Context(), w.tenant, w.helper, bottool.Report{Tool: tool.ID, At: at, State: state, Count: count})
		w.ok(err)
		if news != want {
			t.Fatalf("%s with %d is news: %v", state, count, news)
		}
	}
	has := func(state bottool.State, count int) {
		t.Helper()
		all, err := w.svc.Of(t.Context(), w.tenant, w.ann, w.helper)
		w.ok(err)
		if c := all[0].Connected; c.State != state || c.Count != count {
			t.Fatalf("it is %+v", c)
		}
	}
	note(at, bottool.StateOK, 5, true)
	note(at, bottool.StateOK, 5, false)
	note(at, bottool.StateUnreachable, 0, true)
	has(bottool.StateUnreachable, 5)
	mark := w.kit().Mark()
	note(at, bottool.StateDenied, 0, true)
	if w.kit().Mark() != mark {
		t.Error("telling it starts it all again")
	}

	// What it says of the key before is not about this one.
	_, err = w.svc.Connect(t.Context(), w.tenant, w.ann, w.helper, tool.ID, key("two"))
	w.ok(err)
	has(bottool.StateUntried, 0)
	note(at, bottool.StateDenied, 0, false)
	has(bottool.StateUntried, 0)
	for _, r := range []bottool.Report{{State: "great"}, {State: bottool.StateOK, Count: -1}} {
		_, err := w.svc.Note(t.Context(), w.tenant, w.helper, r)
		w.is(err, errx.TypeValidation)
	}
}

func TestAKeyStaysWithWhoWroteIt(t *testing.T) {
	w := newWorld(t)
	github, context7 := w.add("github"), w.add("context7")
	_, err := w.svc.Connect(t.Context(), w.tenant, w.ann, w.helper, github.ID, key("anns"))
	w.ok(err)
	_, err = w.svc.Connect(t.Context(), w.tenant, w.ann, w.helper, context7.ID, bottool.Connect{})
	w.ok(err)
	w.ok(w.svc.ForgetKeys(t.Context(), w.tenant, identity.NewUserID(), w.helper))
	if n := len(w.kit().Items); n != 2 {
		t.Fatalf("someone else's went too: %d", n)
	}
	w.ok(w.svc.ForgetKeys(t.Context(), w.tenant, w.ann, w.helper))
	if k := w.kit(); len(k.Items) != 1 || k.Items[0].Tool != context7.ID {
		t.Fatalf("it goes on with %+v", k.Items)
	}
	w.ok(w.svc.ForgetBot(t.Context(), w.tenant, w.helper))
	if n := len(w.kit().Items); n != 0 {
		t.Fatalf("a deleted bot has %d", n)
	}
}
