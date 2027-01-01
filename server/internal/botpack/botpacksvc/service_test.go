package botpacksvc_test

import (
	"archive/zip"
	"bytes"
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/botpack/adapters/botpackmem"
	"github.com/ahoy-network/ahoy/server/internal/botpack/adapters/botpackprograms"
	"github.com/ahoy-network/ahoy/server/internal/botpack/botpacksvc"
	"github.com/ahoy-network/ahoy/server/internal/botpack/botpacktest"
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

func code(err error) string {
	var ex *errx.Error
	if errx.As(err, &ex) {
		return ex.Code
	}
	return ""
}

// world has a bot and an agent of ann.
type world struct {
	t          *testing.T
	svc        *botpacksvc.Service
	repo       *botpackmem.Repository
	events     *eventtest.Recorder
	connectors *botpacktest.Connectors
	tenant     identity.TenantID
	ann, bob   identity.UserID
	bot, agent identity.ProgramID
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, connectors: &botpacktest.Connectors{}, repo: botpackmem.New(), events: &eventtest.Recorder{}, tenant: identity.NewTenantID(), ann: identity.NewUserID(), bob: identity.NewUserID()}
	workspaces := workspacesvc.New(workspacemem.New(), platformoss.UnlimitedPlans{}, txn.Inline{}, &eventtest.Recorder{})
	for handle, id := range map[string]*identity.ProgramID{"robot": &w.bot, "laptop": &w.agent} {
		x, err := workspaces.Create(ctx, w.tenant, w.ann, workspace.Create{Handle: handle, Name: handle, Bot: handle == "robot"})
		w.ok(err)
		*id = identity.ProgramOf(x.ID)
	}
	w.svc = botpacksvc.New(w.repo, botpackprograms.New(workspaces, w.connectors), txn.Inline{}, w.events)
	return w
}

func (w *world) ok(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) want(what string, err error, code_ string) {
	w.t.Helper()
	if code(err) != code_ {
		w.t.Errorf("%s: got %v, want %s", what, err, code_)
	}
}

func zipped(t *testing.T, manifest string) []byte {
	t.Helper()
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for name, body := range map[string]string{"bot.yaml": manifest, "Dockerfile": "FROM scratch"} {
		f, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// upload sends a package in two parts.
func (w *world) upload(manifest string) (botpack.Package, error) {
	w.t.Helper()
	content := zipped(w.t, manifest)
	p, err := w.svc.Start(ctx, w.tenant, w.ann, botpack.Upload{Size: int64(len(content))})
	w.ok(err)
	half := len(content) / 2
	p, err = w.svc.Append(ctx, w.tenant, w.ann, p.ID, botpack.Part{Data: content[:half]})
	w.ok(err)
	if p.Manifest != nil {
		w.t.Fatal("read before it was complete")
	}
	return w.svc.Append(ctx, w.tenant, w.ann, p.ID, botpack.Part{Offset: int64(half), Data: content[half:]})
}

func (w *world) install(manifest string) botpack.Setup {
	w.t.Helper()
	p, err := w.upload(manifest)
	w.ok(err)
	s, err := w.svc.Install(ctx, w.tenant, w.ann, w.bot, p.ID)
	w.ok(err)
	return s
}

func ptr[T any](v T) *T { return &v }

const first = `{version: 1, name: Browser, scale: {conversations: {default: 2, max: 4}}, settings: [
  {id: prompt, name: Prompt, type: text, default: Be brief, env: PROMPT},
  {id: tone, name: Tone, type: select, options: [a, b, c], default: a, env: TONE},
  {id: key, name: Key, type: secret, required: true, env: KEY},
  {id: old, name: Old, type: text, env: OLD}]}`

func TestUploading(t *testing.T) {
	w := newWorld(t)
	content := zipped(t, first)
	p, err := w.svc.Start(ctx, w.tenant, w.ann, botpack.Upload{Size: int64(len(content))})
	w.ok(err)
	_, err = w.svc.Append(ctx, w.tenant, w.bob, p.ID, botpack.Part{Data: content})
	w.want("the upload of someone else", err, "NOT_FOUND")
	_, err = w.svc.Append(ctx, w.tenant, w.ann, p.ID, botpack.Part{Offset: 5, Data: content[5:]})
	w.want("a gap", err, "CONFLICT")
	_, err = w.svc.Append(ctx, w.tenant, w.ann, p.ID, botpack.Part{Data: append(content, 'x')})
	w.want("more than announced", err, "VALIDATION")
	_, err = w.svc.Install(ctx, w.tenant, w.ann, w.bot, p.ID)
	w.want("installing half of one", err, "CONFLICT")
	for range 2 { // sending it again changes nothing
		if p, err = w.svc.Append(ctx, w.tenant, w.ann, p.ID, botpack.Part{Data: content}); err != nil || p.Manifest == nil {
			t.Fatalf("%+v, %v", p, err)
		}
	}
	_, err = w.svc.Start(ctx, w.tenant, w.ann, botpack.Upload{Size: 1})
	w.ok(err)
	_, err = w.repo.Lock(ctx, w.tenant, p.ID)
	w.want("the one before, never installed", err, "NOT_FOUND")

	for size, what := range map[int64]string{0: "an empty one", botpack.MaxBytes + 1: "one too large"} {
		_, err = w.svc.Start(ctx, w.tenant, w.ann, botpack.Upload{Size: size})
		w.want(what, err, "VALIDATION")
	}
}

func TestTakingOneOfTheCatalog(t *testing.T) {
	w := newWorld(t)
	_, err := w.svc.Take(ctx, w.tenant, w.ann, "nothing")
	w.want("one that is not there", err, "NOT_FOUND")
	for _, k := range botpack.Catalog() {
		p, err := w.svc.Take(ctx, w.tenant, w.ann, k.ID)
		w.ok(err)
		if p.Manifest == nil || p.Manifest.Name != k.Manifest.Name || p.Received != p.Size {
			t.Errorf("%s: got %+v", k.ID, p)
		}
		got, err := w.repo.Content(ctx, w.tenant, p.ID)
		w.ok(err)
		if !bytes.Equal(got, k.Content) {
			t.Errorf("%s: its zip is another", k.ID)
		}
		_, err = w.svc.Install(ctx, w.tenant, w.ann, w.bot, p.ID)
		w.want("a connector in a bot", err, "VALIDATION")
	}
}

func TestAPackageThatIsWrongIsThrownAway(t *testing.T) {
	w := newWorld(t)
	p, err := w.upload("{version: 1, name: x, model: y}")
	if err == nil || !strings.Contains(err.Error(), "model") {
		t.Fatalf("it has to say what is wrong: %v", err)
	}
	_, err = w.repo.Lock(ctx, w.tenant, p.ID)
	w.want("the package", err, "NOT_FOUND")
}

func TestConfiguring(t *testing.T) {
	w := newWorld(t)
	_, err := w.svc.Get(ctx, w.tenant, w.ann, w.bot)
	w.want("a bot without a package", err, "NOT_FOUND")
	s := w.install(first)
	if got := s.Missing(); !reflect.DeepEqual(got, []string{"key"}) {
		t.Errorf("missing %v", got)
	}
	configure := func(c botpack.Configure) (botpack.Setup, error) {
		return w.svc.Configure(ctx, w.tenant, w.ann, w.bot, c)
	}
	w.events.Reset()

	s, err = configure(botpack.Configure{Values: map[string]*string{"tone": ptr("b"), "key": ptr("s3cret"), "prompt": ptr("")}, Conversations: ptr(4)})
	w.ok(err)
	value := func(id string) string { x, _ := s.Manifest.Setting(id); return s.Value(x) }
	if value("tone") != "b" || value("key") != "s3cret" || value("prompt") != "" || len(s.Missing()) != 0 {
		t.Errorf("chosen: %+v", s)
	}
	if n, e := s.AtOnce(); n != 4 || e != 1 {
		t.Errorf("at once: %d in %d", n, e)
	}
	for _, e := range w.events.Events() {
		if strings.Contains(string(e.Payload), "s3cret") || strings.Contains(e.Summary, "s3cret") {
			t.Error("an event tells a secret")
		}
	}

	revision, events := s.Revision, len(w.events.Events())
	s, err = configure(botpack.Configure{Values: map[string]*string{"tone": ptr("b")}, Conversations: ptr(4)})
	w.ok(err)
	if s.Revision != revision || len(w.events.Events()) != events {
		t.Error("the same again changes nothing")
	}
	s, err = configure(botpack.Configure{Values: map[string]*string{"tone": nil, "key": ptr(""), "prompt": nil}, Conversations: ptr(0)})
	w.ok(err)
	if n, _ := s.AtOnce(); value("tone") != "a" || value("key") != "" || value("prompt") != "Be brief" || n != 2 {
		t.Errorf("back to the package: %+v", s)
	}

	if s.While() != botpack.WhileSteer {
		t.Errorf("nobody said what it does while it works: %q", s.While())
	}
	for _, x := range []struct{ chosen, want botpack.WhileWorking }{{botpack.WhileQueue, botpack.WhileQueue}, {"", botpack.WhileSteer}} {
		before := s.Revision
		s, err = configure(botpack.Configure{WhileWorking: &x.chosen})
		w.ok(err)
		if s.While() != x.want || s.Revision == before {
			t.Errorf("chose %q: %q", x.chosen, s.While())
		}
	}

	for what, c := range map[string]botpack.Configure{
		"no such way to work":   {WhileWorking: ptr(botpack.WhileWorking("stop"))},
		"a setting it has not":  {Values: map[string]*string{"model": ptr("x")}},
		"not one of its values": {Values: map[string]*string{"tone": ptr("z")}},
		"more than the package": {Conversations: ptr(5)},
		"less than one":         {Environments: ptr(-1)},
	} {
		_, err = configure(c)
		w.want(what, err, "VALIDATION")
	}
	_, err = w.svc.Configure(ctx, w.tenant, w.bob, w.bot, botpack.Configure{})
	w.want("someone else's bot", err, "NOT_FOUND")
	_, err = w.svc.Get(ctx, w.tenant, w.ann, w.agent)
	w.want("an agent that is not a bot", err, "BUSINESS")
}

func TestAnotherVersionKeepsWhatStillFits(t *testing.T) {
	w := newWorld(t)
	before := w.install(first)
	_, err := w.svc.Configure(ctx, w.tenant, w.ann, w.bot, botpack.Configure{
		Values: map[string]*string{"tone": ptr("b"), "key": ptr("s3cret"), "old": ptr("gone")}, Conversations: ptr(4),
	})
	w.ok(err)
	s := w.install(`{version: 1, name: Browser, while_working: queue, scale: {conversations: {max: 3}}, settings: [
	  {id: prompt, name: Prompt, type: text, default: Be long, env: PROMPT},
	  {id: tone, name: Tone, type: select, options: [b, d], default: d, env: TONE},
	  {id: key, name: Key, type: secret, env: KEY},
	  {id: more, name: More, type: text, required: true, env: MORE}]}`)
	if !reflect.DeepEqual(s.Values, map[string]string{"tone": "b"}) || s.Secrets["key"].Value != "s3cret" || len(s.Secrets) != 1 {
		t.Errorf("kept %+v and %d secrets", s.Values, len(s.Secrets))
	}
	if n, _ := s.AtOnce(); n != 3 || !reflect.DeepEqual(s.Missing(), []string{"more"}) {
		t.Errorf("%d at once, missing %v", n, s.Missing())
	}
	if x, _ := s.Manifest.Setting("prompt"); s.Value(x) != "Be long" || s.While() != botpack.WhileQueue {
		t.Error("what nobody chose follows the package")
	}
	_, err = w.repo.Lock(ctx, w.tenant, before.Package)
	w.want("the former package", err, "NOT_FOUND")

	s = w.install(`{version: 1, name: Browser, settings: [{id: tone, name: Tone, type: secret, env: TONE}]}`)
	if len(s.Values) != 0 || len(s.Secrets) != 0 {
		t.Errorf("a value does not become a secret: %+v", s)
	}
}

func TestTheManifestAsItWasUploaded(t *testing.T) {
	w := newWorld(t)
	_, err := w.svc.Manifest(ctx, w.tenant, w.ann, w.bot)
	w.want("a bot without a package", err, "NOT_FOUND")
	for _, version := range []string{"# the first\n" + first, "# the second\n" + first} {
		w.install(version)
		_, err := w.svc.Configure(ctx, w.tenant, w.ann, w.bot, botpack.Configure{Values: map[string]*string{"key": ptr("s3cret")}})
		w.ok(err)
		if got, err := w.svc.Manifest(ctx, w.tenant, w.ann, w.bot); err != nil || got != version {
			t.Errorf("got %q, %v", got, err)
		}
	}
	_, err = w.svc.Manifest(ctx, w.tenant, w.bob, w.bot)
	w.want("someone else", err, "NOT_FOUND")
}

func TestABotThatGoesAway(t *testing.T) {
	w := newWorld(t)
	w.install(first)
	_, err := w.svc.Configure(ctx, w.tenant, w.ann, w.bot, botpack.Configure{Values: map[string]*string{"tone": ptr("b"), "key": ptr("s3cret")}})
	w.ok(err)
	secrets := func() int {
		s, err := w.repo.Setup(ctx, w.tenant, w.bot)
		w.ok(err)
		return len(s.Secrets)
	}
	w.ok(w.svc.ForgetSecrets(ctx, w.tenant, w.bob, w.bot))
	if secrets() != 1 {
		t.Error("those of someone else stay")
	}
	for range 2 { // the event may be delivered again
		w.ok(w.svc.ForgetSecrets(ctx, w.tenant, w.ann, w.bot))
	}
	if s, err := w.svc.Get(ctx, w.tenant, w.ann, w.bot); err != nil || len(s.Secrets) != 0 || s.Values["tone"] != "b" {
		t.Errorf("only the secrets go: %+v, %v", s, err)
	}
	for range 2 {
		w.ok(w.svc.ForgetBot(ctx, w.tenant, w.bot))
	}
	_, err = w.svc.Get(ctx, w.tenant, w.ann, w.bot)
	w.want("what it had", err, "NOT_FOUND")
}
