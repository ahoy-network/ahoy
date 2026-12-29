package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/hashicorp/yamux"
)

const runnerKey = "ahr_team_secret"

// wharf is an Ahoy that wants some bots.
type wharf struct {
	*httptest.Server
	mu      sync.Mutex
	mark    int
	bots    []wantedBot
	logs    []string
	reports []botReport
	keys    int
	log     string
	shut    bool
	pages   bool
	lines   chan *yamux.Session
}

func newWharf(t *testing.T, bots ...wantedBot) *wharf {
	t.Helper()
	w := &wharf{mark: 1, bots: bots, lines: make(chan *yamux.Session, 10)}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /runner/work", func(out http.ResponseWriter, r *http.Request) {
		var in struct{ Mark string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		for end := time.Now().Add(50 * time.Millisecond); ; time.Sleep(time.Millisecond) {
			w.mu.Lock()
			work := botWork{Mark: strings.Repeat("m", w.mark), Logs: w.logs, Pages: w.pages}
			if in.Mark != work.Mark {
				work.Bots = w.bots
			}
			if work.Bots != nil || len(w.logs) > 0 || time.Now().After(end) {
				w.logs = nil
				w.mu.Unlock()
				_ = json.NewEncoder(out).Encode(work)
				return
			}
			w.mu.Unlock()
		}
	})
	mux.HandleFunc("POST /runner/bots/{id}/report", func(out http.ResponseWriter, r *http.Request) {
		var in botReport
		_ = json.NewDecoder(r.Body).Decode(&in)
		w.mu.Lock()
		defer w.mu.Unlock()
		w.reports = append(w.reports, in)
		out.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /runner/bots/{id}/key/{place}", func(out http.ResponseWriter, _ *http.Request) {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.keys++
		_, _ = io.WriteString(out, `{"secret":"ahk_new"}`)
	})
	mux.HandleFunc("GET /runner/bots/{id}/package/{pack}", func(out http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(out, "tar of "+r.PathValue("pack"))
	})
	mux.HandleFunc("GET /runner/pages", func(out http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(out, r, nil)
		if err != nil {
			return
		}
		ws.SetReadLimit(-1)
		line, err := yamux.Client(websocket.NetConn(r.Context(), ws, websocket.MessageBinary), nil)
		if err != nil {
			return
		}
		w.lines <- line
		<-line.CloseChan()
	})
	mux.HandleFunc("PUT /runner/bots/{id}/log", func(out http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		w.mu.Lock()
		defer w.mu.Unlock()
		w.log = string(raw)
		out.WriteHeader(http.StatusNoContent)
	})
	w.Server = httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		w.mu.Lock()
		shut := w.shut
		w.mu.Unlock()
		if shut || r.Header.Get("Authorization") != "Bearer "+runnerKey {
			out.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(out, `{"error":{"message":"invalid runner key"}}`)
			return
		}
		mux.ServeHTTP(out, r)
	}))
	t.Cleanup(w.Close)
	return w
}

func (w *wharf) want(change func(b *wantedBot)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.bots = slices.Clone(w.bots)
	change(&w.bots[0])
	w.mark++
}

// until waits for a report like that one.
func (w *wharf) until(t *testing.T, what string, like func(botReport) bool) botReport {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		w.mu.Lock()
		all := w.reports
		w.mu.Unlock()
		if len(all) > 0 && like(all[len(all)-1]) {
			return all[len(all)-1]
		}
	}
	t.Fatalf("never %s: %+v", what, w.reports)
	return botReport{}
}

// hull runs bots in memory.
type hull struct {
	mu     sync.Mutex
	runs   map[string]map[int]botSight
	env    map[string]string
	images map[string]string // what each was built from
	data   map[string]bool
	did    []string
	broken string        // the package that does not build
	slow   chan struct{} // a build waits for it
	ends   bool          // bots end as soon as they start
}

func newHull() *hull {
	return &hull{runs: map[string]map[int]botSight{}, images: map[string]string{}, data: map[string]bool{}}
}

func (h *hull) note(what string) { h.did = append(h.did, what) }

func (h *hull) ready(context.Context) (int, int, error) { return 1000, 2, nil }

func (h *hull) all(context.Context) ([]string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Collect(maps.Keys(h.runs)), nil
}

func (h *hull) look(_ context.Context, bot string) (map[int]botSight, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return maps.Clone(h.runs[bot]), nil
}

func (h *hull) built(_ context.Context, w wantedBot) (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.images[w.Package] != "", nil
}

func (h *hull) build(ctx context.Context, w wantedBot, pack io.Reader) error {
	raw, err := io.ReadAll(pack)
	if err != nil {
		return err
	}
	if h.slow != nil {
		select {
		case <-h.slow:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.note("build " + w.Package)
	if w.Package == h.broken {
		return errors.New("step 3: no such package")
	}
	h.images[w.Package] = string(raw)
	return nil
}

func (h *hull) start(_ context.Context, w wantedBot, n int, env map[string]string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.note(which("start "+w.Package, n))
	h.env, h.data[w.ID] = env, true
	if h.runs[w.ID] == nil {
		h.runs[w.ID] = map[int]botSight{}
	}
	h.runs[w.ID][n] = botSight{Up: !h.ends, Failing: h.ends, Revision: w.Revision, Restarts: w.Restarts}
	return nil
}

// which names the environments after the first.
func which(what string, n int) string {
	if n > 1 {
		what += " #" + strconv.Itoa(n)
	}
	return what
}

func (h *hull) stop(_ context.Context, bot string, n int) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.note(which("stop", n))
	if delete(h.runs[bot], n); len(h.runs[bot]) == 0 {
		delete(h.runs, bot)
	}
	return nil
}

func (h *hull) wipe(_ context.Context, bot string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.note("wipe")
	delete(h.runs, bot)
	delete(h.data, bot)
	return nil
}

func (h *hull) forget(ctx context.Context, bot string) error { return h.wipe(ctx, bot) }

func (h *hull) log(context.Context, string, int) (string, error) { return "it says why", nil }

// dial reaches an echo that first says where it is.
func (h *hull) dial(_ context.Context, bot string, n, port int) (io.ReadWriteCloser, error) {
	near, far := net.Pipe()
	go func() {
		_, _ = fmt.Fprintf(far, "%s %d %d\n", bot, n, port)
		_, _ = io.Copy(far, far)
		_ = far.Close()
	}()
	return near, nil
}

func (h *hull) done() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.did)
}

// quick is the program, without its pauses.
func quick() *CLI {
	m := New(io.Discard, io.Discard)
	m.Wait = func(ctx context.Context, d time.Duration) error { return sleep(ctx, min(d, 10*time.Millisecond)) }
	return m
}

func startRunner(t *testing.T, w *wharf, h *hull) (stop func() error) {
	t.Helper()
	m := quick()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- m.runBots(ctx, m.api(w.URL, runnerKey), h) }()
	var once sync.Once
	var err error
	stop = func() error { once.Do(func() { cancel(); err = <-done }); return err }
	t.Cleanup(func() { _ = stop() })
	return stop
}

func one() wantedBot {
	return wantedBot{ID: "b1", Handle: "browser", On: true, Revision: 1, Package: "p1", Env: map[string]string{"TONE": "kind"}, Conversations: 3}
}

func is(state string) func(botReport) bool { return func(r botReport) bool { return r.State == state } }

func TestRunnerTurnsABotOnAndOff(t *testing.T) {
	w, h := newWharf(t, one()), newHull()
	startRunner(t, w, h)
	r := w.until(t, "running", is(botRunning))
	if !r.Serving || r.Revision != 1 || h.images["p1"] != "tar of p1" {
		t.Errorf("got %+v from %v", r, h.images)
	}
	if want := map[string]string{"TONE": "kind", "AHOY_URL": w.URL, "AHOY_TOKEN": "ahk_new", "AHOY_CONVERSATIONS": "3"}; !maps.Equal(h.env, want) {
		t.Errorf("it got %v", h.env)
	}
	w.want(func(b *wantedBot) { b.Restarts++ })
	w.until(t, "restarted", func(r botReport) bool { return r.State == botRunning && r.Restarts == 1 })
	w.want(func(b *wantedBot) { b.On = false })
	w.until(t, "stopped", is(botStopped))
	if want := []string{"build p1", "stop", "start p1", "stop", "start p1", "stop"}; !slices.Equal(h.done(), want) {
		t.Errorf("did %v", h.done())
	}
	if !h.data["b1"] {
		t.Error("turning it off deleted its data")
	}
}

func TestRunnerKeepsTheVersionBeforeOneThatDoesNotBuild(t *testing.T) {
	w, h := newWharf(t, one()), newHull()
	h.broken = "p2"
	startRunner(t, w, h)
	w.until(t, "running", is(botRunning))
	w.want(func(b *wantedBot) { b.Package, b.Revision = "p2", 2 })
	r := w.until(t, "failed", is(botFailed))
	if !r.Serving || !strings.Contains(r.Detail, "step 3") || r.Revision != 2 {
		t.Errorf("got %+v", r)
	}
	if s, _ := h.look(t.Context(), "b1"); s[1].Revision != 1 {
		t.Errorf("what runs is %+v", s)
	}
	w.want(func(b *wantedBot) { b.Package, b.Revision = "p3", 3 })
	w.until(t, "running the next one", func(r botReport) bool { return r.State == botRunning && r.Revision == 3 })
}

func TestRunnerRunsSeveralEnvironments(t *testing.T) {
	three := one()
	three.Environments = 3
	w, h := newWharf(t, three), newHull()
	startRunner(t, w, h)
	all := func(up int, revision int64) func(botReport) bool {
		return func(r botReport) bool { return r.State == botRunning && r.Up == up && r.Revision == revision }
	}
	w.until(t, "running", all(3, 1))
	w.want(func(b *wantedBot) { b.Environments, b.Revision = 2, 2 })
	w.until(t, "running two", all(2, 2))
	// The one that is too many goes first, and the others one after another.
	want := []string{"build p1", "stop", "start p1", "stop #2", "start p1 #2", "stop #3", "start p1 #3", "stop #3", "stop", "start p1", "stop #2", "start p1 #2"}
	if !slices.Equal(h.done(), want) {
		t.Errorf("did %q", h.done())
	}
}

func TestAVersionThatEndsTakesOneEnvironmentOnly(t *testing.T) {
	two := one()
	two.Environments = 2
	w, h := newWharf(t, two), newHull()
	startRunner(t, w, h)
	w.until(t, "running", func(r botReport) bool { return r.State == botRunning && r.Up == 2 })
	h.mu.Lock()
	h.ends = true
	h.mu.Unlock()
	w.want(func(b *wantedBot) { b.Revision = 2 })
	r := w.until(t, "failed", is(botFailed))
	if !r.Serving || r.Up != 1 || !strings.Contains(r.Detail, "it says why") {
		t.Errorf("got %+v", r)
	}
	if s, _ := h.look(t.Context(), "b1"); s[2].Revision != 1 || !s[2].Up {
		t.Errorf("the other is %+v", s[2])
	}
}

func TestRunnerConnectsAPageAndComesBack(t *testing.T) {
	alone := one()
	alone.Places = []map[string]string{{"LINKS": "https://links"}}
	w, h := newWharf(t, alone), newHull()
	w.pages = true
	startRunner(t, w, h)
	w.until(t, "running", is(botRunning))
	if h.env["LINKS"] != "https://links" {
		t.Errorf("it got %v", h.env)
	}
	reach := func(line *yamux.Session, call string) string {
		s, err := line.Open()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = s.Close() }()
		_, _ = io.WriteString(s, call+"\nhello\n")
		_ = s.SetDeadline(time.Now().Add(5 * time.Second))
		from, all := bufio.NewReader(s), ""
		for range 2 {
			line, err := from.ReadString('\n')
			if all += line; err != nil {
				break
			}
		}
		return all
	}
	for range 2 {
		line := <-w.lines
		if got := reach(line, `{"bot":"b1","place":2,"port":6080}`); got != "b1 2 6080\nhello\n" {
			t.Errorf("got %q", got)
		}
		for _, bad := range []string{`{"bot":"other","place":1,"port":6080}`, `{"bot":"b1","place":0,"port":6080}`, `{"bot":"b1","place":1,"port":0}`, "what"} {
			if got := reach(line, bad); got != "" {
				t.Errorf("%s reached %q", bad, got)
			}
		}
		_ = line.Close() // it opens another
	}
}

func TestLocalhostOfTheMachineFromAContainer(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, r.Host) }))
	defer s.Close()
	_, port, _ := net.SplitHostPort(s.Listener.Addr().String())
	// Nobody listens at that address: only the machine does.
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://127.0.0.9:"+port, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := (&http.Client{Transport: localhostAt("127.0.0.1")}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if got, _ := io.ReadAll(res.Body); string(got) != "127.0.0.9:"+port {
		t.Errorf("it was asked for %s", got)
	}
}

func TestRunnerLeavesABuildThatIsNoLongerWanted(t *testing.T) {
	w, h := newWharf(t, one()), newHull()
	h.slow = make(chan struct{})
	startRunner(t, w, h)
	w.until(t, "building", is(botBuilding))
	w.want(func(b *wantedBot) { b.On = false })
	w.until(t, "stopped", is(botStopped))
	if len(h.done()) != 0 {
		t.Errorf("did %v", h.done())
	}
}

func TestRunnerStartsAgainWhatBroke(t *testing.T) {
	w, h := newWharf(t, one()), newHull()
	h.images["p1"] = "built"
	h.runs["b1"] = map[int]botSight{1: {Broken: true, Revision: 1}}
	startRunner(t, w, h)
	w.until(t, "running", is(botRunning))
	if !slices.Equal(h.done(), []string{"stop", "start p1"}) {
		t.Errorf("did %v", h.done())
	}
}

func TestRunnerSaysWhyABotEnds(t *testing.T) {
	w, h := newWharf(t, one()), newHull()
	h.ends = true
	startRunner(t, w, h)
	if r := w.until(t, "failed", is(botFailed)); r.Serving || !strings.Contains(r.Detail, "it says why") {
		t.Errorf("got %+v", r)
	}
}

func TestRunnerDeletesTheDataOnce(t *testing.T) {
	b := one()
	b.Wipes = 1
	w, h := newWharf(t, b), newHull()
	h.data["b1"] = true
	stop := startRunner(t, w, h)
	w.until(t, "running", func(r botReport) bool { return r.State == botRunning && r.Wipes == 1 })
	if err := stop(); err != nil {
		t.Fatal(err)
	}
	// Another runner knows by the server that it was done.
	w.want(func(b *wantedBot) { b.Wiped = 1 })
	w.mu.Lock()
	w.reports = nil
	w.mu.Unlock()
	startRunner(t, w, h)
	w.until(t, "running again", is(botRunning))
	if n := len(slices.DeleteFunc(h.done(), func(s string) bool { return s != "wipe" })); n != 1 {
		t.Errorf("deleted %d times: %v", n, h.done())
	}
}

func TestRunnerFindsWhatRunsAlready(t *testing.T) {
	w, h := newWharf(t, one()), newHull()
	h.runs["b1"] = map[int]botSight{1: {Up: true, Revision: 1}}
	h.runs["lost"] = map[int]botSight{1: {Up: true}}
	h.data["lost"] = true
	stop := startRunner(t, w, h)
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		w.mu.Lock()
		told := len(w.reports)
		w.mu.Unlock()
		if told == 2 {
			break
		}
	}
	if err := stop(); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(w.reports, is(botRunning)) || !slices.ContainsFunc(w.reports, is(botStopped)) {
		t.Errorf("told %+v", w.reports)
	}
	if !slices.Equal(h.done(), []string{"stop"}) || !h.data["lost"] {
		t.Errorf("did %v, kept %v", h.done(), h.data)
	}
	if _, there := h.runs["lost"]; there {
		t.Error("one that the server does not know goes on")
	}
}

func TestRunnerLeavesNothingOfADeletedBot(t *testing.T) {
	w, h := newWharf(t, wantedBot{ID: "b1", Gone: true}), newHull()
	h.data["b1"] = true
	startRunner(t, w, h)
	w.until(t, "gone", func(r botReport) bool { return r.Gone })
	if h.data["b1"] {
		t.Error("its data is still there")
	}
}

func TestRunnerSendsALog(t *testing.T) {
	w, h := newWharf(t, one()), newHull()
	startRunner(t, w, h)
	w.until(t, "running", is(botRunning))
	w.mu.Lock()
	w.logs = []string{"b1"}
	w.mu.Unlock()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		w.mu.Lock()
		got := w.log
		w.mu.Unlock()
		if got == "it says why" {
			return
		}
	}
	t.Error("it was not sent")
}

func TestRunnerEndsWithoutItsKeyAndLeavesTheBots(t *testing.T) {
	w, h := newWharf(t, one()), newHull()
	m := quick()
	done := make(chan error, 1)
	go func() { done <- m.runBots(t.Context(), m.api(w.URL, runnerKey), h) }()
	w.until(t, "running", is(botRunning))
	w.mu.Lock()
	w.shut = true
	w.mu.Unlock()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "no longer works") {
			t.Errorf("got %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("it goes on")
	}
	if len(h.runs) != 1 {
		t.Error("its bots were stopped")
	}
}
