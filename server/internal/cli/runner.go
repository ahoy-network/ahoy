package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// botLook is how often the runner looks at how its bots are.
	botLook = 3 * time.Second
	// retryMost is the longest pause before what failed is tried again.
	retryMost = 30 * time.Minute
	// maxDetail is how much is told of what went wrong.
	maxDetail = 4 << 10
)

// What the runner says that a bot is doing.
const (
	botBuilding = "building"
	botStarting = "starting"
	botRunning  = "running"
	botStopped  = "stopped"
	botFailed   = "failed"
)

// botWork is what the server wants to be true.
type botWork struct {
	Mark string      `json:"mark"`
	Bots []wantedBot `json:"bots"` // null when it is the same as before
	Logs []string    `json:"logs"`
	// Pages is that the server shows the pages of bots.
	Pages bool `json:"pages"`
}

type wantedBot struct {
	ID            string            `json:"id"`
	Handle        string            `json:"handle"`
	On            bool              `json:"on"`
	Gone          bool              `json:"gone"`
	Restarts      int64             `json:"restarts"`
	Wipes         int64             `json:"wipes"`
	Wiped         int64             `json:"wiped"`
	Revision      int64             `json:"revision"`
	Package       string            `json:"package"`
	Env           map[string]string `json:"env"`
	Files         map[string]string `json:"files"`
	Environments  int               `json:"environments"`
	Conversations int               `json:"conversations"`
	// Places are what each environment gets alone, in their order.
	Places   []map[string]string `json:"places"`
	MemoryMB int                 `json:"memory_mb"`
	CPU      float64             `json:"cpu"`
}

// same reports whether a container made for one serves for the other.
func (w wantedBot) same(o wantedBot) bool {
	return w.On == o.On && w.Gone == o.Gone && w.Restarts == o.Restarts && w.Wipes == o.Wipes && w.Revision == o.Revision && w.Package == o.Package
}

type botReport struct {
	State    string `json:"state"`
	Detail   string `json:"detail"`
	Serving  bool   `json:"serving"`
	Up       int    `json:"up"`
	Revision int64  `json:"revision"`
	Restarts int64  `json:"restarts"`
	Wipes    int64  `json:"wipes"`
	Gone     bool   `json:"gone"`
}

// places is how many environments the bot has, numbered from 1.
func (w wantedBot) places() int { return max(1, w.Environments) }

// botPlace is where bots run, each in one or more environments, which share
// nothing. Whatever they run in, this is all that is asked of it. Nothing is remembered outside of it, so the runner may start again at
// any time.
type botPlace interface {
	// ready prepares it, and says how much memory (MB) and how many CPUs it has.
	ready(ctx context.Context) (memory, cpus int, err error)
	// all returns the bots that have something running, or that had.
	all(ctx context.Context) ([]string, error)
	// look returns the environments of a bot that are there, by their number.
	look(ctx context.Context, bot string) (map[int]botSight, error)
	built(ctx context.Context, w wantedBot) (bool, error)
	// build takes the package as a tar.
	build(ctx context.Context, w wantedBot, pack io.Reader) error
	// start replaces what runs in an environment. env is everything it gets.
	start(ctx context.Context, w wantedBot, n int, env map[string]string) error
	// stop lets an environment finish what it is answering. Its data stays.
	stop(ctx context.Context, bot string, n int) error
	// wipe stops them all and deletes their data.
	wipe(ctx context.Context, bot string) error
	// forget deletes everything there is of a bot.
	forget(ctx context.Context, bot string) error
	log(ctx context.Context, bot string, n int) (string, error)
	// dial connects to a port that an environment has in its own localhost.
	dial(ctx context.Context, bot string, n, port int) (io.ReadWriteCloser, error)
}

// botSight is how an environment of a bot was found.
type botSight struct {
	Up       bool // running for long enough to trust it
	Failing  bool // it ends as soon as it starts
	Broken   bool // it has to be started again, whatever its version
	Revision int64
	Restarts int64
}

type botRunner struct {
	cli    *CLI
	server *api
	place  botPlace
	one    sync.Mutex // held while something is built: a build takes the machine

	mu   sync.Mutex
	bots map[string]*keeper
	all  sync.WaitGroup
}

// runner makes true what a server wants of its bots, until it is told to stop.
// The bots go on without it.
func (c *CLI) runner(ctx context.Context, args []string) error {
	if err := c.parse("runner", args, func(*flag.FlagSet) {}); err != nil {
		return err
	}
	server, err := serverURL(os.Getenv("AHOY_URL"))
	if err != nil {
		return fmt.Errorf("AHOY_URL: %w", err)
	}
	secret := strings.TrimSpace(os.Getenv("AHOY_RUNNER_KEY"))
	team, _, ok := strings.Cut(strings.TrimPrefix(secret, "ahr_"), "_")
	if !ok || !strings.HasPrefix(secret, "ahr_") {
		return errors.New("AHOY_RUNNER_KEY is missing: an administrator gets it in the settings of the server, under Machines")
	}
	program, err := exec.LookPath("docker")
	if err != nil {
		return errors.New("docker is not installed here")
	}
	// Bots reach the internet and no private network, except what is here.
	allow, err := openings(os.Getenv("AHOY_RUNNER_ALLOW"))
	if err != nil {
		return fmt.Errorf("AHOY_RUNNER_ALLOW: %w", err)
	}
	calls := c.api(server, secret)
	if host := strings.TrimSpace(os.Getenv("AHOY_RUNNER_LOCALHOST")); host != "" {
		if at, err := url.Parse(server); err == nil && loopback(at.Hostname()) {
			calls.http.Transport = localhostAt(host)
		}
	}
	return c.runBots(ctx, calls, &dockerPlace{program: program, team: team, server: server, allow: allow})
}

// localhostAt calls the localhost of the machine from a container, whose own
// localhost is another: there the machine has a name.
func localhostAt(host string) *http.Transport {
	return &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			_, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			return (&net.Dialer{Timeout: 30 * time.Second}).DialContext(ctx, network, net.JoinHostPort(host, port))
		},
		IdleConnTimeout: 90 * time.Second,
	}
}

func (c *CLI) runBots(ctx context.Context, server *api, place botPlace) error {
	r := &botRunner{cli: c, server: server, place: place, bots: map[string]*keeper{}}
	defer r.all.Wait()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	memory, cpus, err := place.ready(ctx)
	if err != nil {
		return err
	}
	c.say("Running the bots of %s\n", server.base)
	showing := false
	for mark := ""; ; {
		var work botWork
		err := server.call(ctx, http.MethodPost, "/runner/work", map[string]any{"mark": mark, "version": Version, "memory_mb": memory, "cpus": cpus}, &work)
		switch {
		case ctx.Err() != nil:
			return nil
		case isStatus(err, http.StatusUnauthorized):
			return errors.New("the key of this runner no longer works; an administrator can make another in the settings of the server, under Machines")
		case err != nil:
			c.warn("ahoy: %s; trying again\n", err)
			if c.Wait(ctx, tryAgain) != nil {
				return nil
			}
			continue
		}
		if work.Bots != nil && work.Mark != mark {
			if err := r.take(ctx, work.Bots); err != nil {
				c.warn("ahoy: %s; trying again\n", err)
				if c.Wait(ctx, tryAgain) != nil {
					return nil
				}
				continue
			}
			mark = work.Mark
		}
		if work.Pages && !showing {
			showing = true
			r.all.Go(func() { r.showPages(ctx) })
		}
		for _, bot := range work.Logs {
			r.all.Go(func() { r.sendLog(ctx, bot) })
		}
	}
}

// take gives each bot to who keeps it. One that runs here and that the server
// does not know is stopped, and its data stays.
func (r *botRunner) take(ctx context.Context, wanted []wantedBot) error {
	here, err := r.place.all(ctx)
	if err != nil {
		return err
	}
	for _, id := range here {
		if !slices.ContainsFunc(wanted, func(w wantedBot) bool { return w.ID == id }) {
			wanted = append(wanted, wantedBot{ID: id, Handle: id})
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, w := range wanted {
		k := r.bots[w.ID]
		if k == nil {
			k = &keeper{r: r, news: make(chan struct{}, 1), wiped: w.Wiped}
			r.bots[w.ID] = k
			k.want(w)
			r.all.Go(func() { k.keep(ctx) })
			continue
		}
		k.want(w)
	}
	return nil
}

func (r *botRunner) sendLog(ctx context.Context, bot string) {
	text, err := r.logs(ctx, bot)
	if err != nil {
		text = "The log cannot be read: " + err.Error()
	}
	if _, _, err := r.server.send(ctx, http.MethodPut, "/runner/bots/"+url.PathEscape(bot)+"/log", "text/plain", strings.NewReader(text)); err != nil && ctx.Err() == nil {
		r.cli.warn("ahoy: a log could not be sent: %s\n", err)
	}
}

// logs is the end of what each environment of a bot wrote.
func (r *botRunner) logs(ctx context.Context, bot string) (string, error) {
	there, err := r.place.look(ctx, bot)
	if err != nil {
		return "", err
	}
	var all strings.Builder
	for _, n := range slices.Sorted(maps.Keys(there)) {
		text, err := r.place.log(ctx, bot, n)
		if err != nil {
			return "", err
		}
		if len(there) == 1 {
			return text, nil
		}
		_, _ = fmt.Fprintf(&all, "Environment %d\n\n%s\n\n", n, tail(text, maxLog/len(there)))
	}
	return all.String(), nil
}

// pack opens the package of a bot, as a tar.
func (r *botRunner) pack(ctx context.Context, w wantedBot) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.server.base+"/runner/bots/"+url.PathEscape(w.ID)+"/package/"+url.PathEscape(w.Package), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+r.server.secret)
	hc := *r.server.http
	hc.Timeout = 0 // it is read as fast as it is built
	res, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, maxAnswer))
		_ = res.Body.Close()
		return nil, refusal(r.server.base, res, raw)
	}
	return res.Body, nil
}

// keeper makes one bot be as it is wanted, one step at a time.
type keeper struct {
	r     *botRunner
	news  chan struct{}
	wiped int64

	mu     sync.Mutex
	wanted wantedBot
	drop   context.CancelFunc // ends a build that is no longer wanted

	// Of keep alone.
	told  *botReport
	tries int
	next  time.Time // when to try again
	last  botReport // what failed, until then
}

func (k *keeper) want(w wantedBot) {
	k.mu.Lock()
	changed := !k.wanted.same(w)
	k.wanted = w
	if changed && k.drop != nil {
		k.drop()
	}
	k.mu.Unlock()
	if changed {
		select {
		case k.news <- struct{}{}:
		default:
		}
	}
}

func (k *keeper) keep(ctx context.Context) {
	look := time.NewTicker(botLook)
	defer look.Stop()
	for {
		k.mu.Lock()
		w := k.wanted
		k.mu.Unlock()
		k.step(ctx, w)
		select {
		case <-ctx.Done():
			return
		case <-k.news:
			k.tries, k.next = 0, time.Time{}
		case <-look.C:
		}
	}
}

// step brings the bot closer to what is wanted, and tells how it is.
func (k *keeper) step(ctx context.Context, w wantedBot) {
	now := botReport{Revision: w.Revision, Restarts: w.Restarts, Wipes: k.wiped}
	if time.Now().Before(k.next) {
		// What serves meanwhile may have changed.
		if s, err := k.r.place.look(ctx, w.ID); err == nil {
			k.last.Up = up(s)
			k.last.Serving = k.last.Up > 0
		}
		_ = k.tell(ctx, w, k.last)
		return
	}
	err := k.reach(ctx, w, &now)
	if ctx.Err() != nil {
		return
	}
	k.mu.Lock()
	changed := !k.wanted.same(w)
	k.mu.Unlock()
	if changed {
		return // it is about something that nobody wants any more
	}
	if err != nil {
		now.State, now.Detail = botFailed, err.Error()
		if s, err := k.r.place.look(ctx, w.ID); err == nil {
			now.Up = up(s)
			now.Serving = now.Up > 0
		}
		k.tries++
		k.next, k.last = time.Now().Add(min(retryMost, time.Minute<<min(k.tries-1, 5))), now
		k.r.cli.warn("ahoy: %s: %s\n", w.Handle, lastLine(now.Detail))
	}
	_ = k.tell(ctx, w, now)
}

func (k *keeper) reach(ctx context.Context, w wantedBot, now *botReport) error {
	place := k.r.place
	if w.Gone {
		if k.told != nil && k.told.Gone {
			now.State, now.Gone = botStopped, true
			return nil
		}
		if err := place.forget(ctx, w.ID); err != nil {
			return err
		}
		now.State, now.Gone = botStopped, true
		return nil
	}
	if w.Wipes > k.wiped {
		if err := place.wipe(ctx, w.ID); err != nil {
			return err
		}
		k.wiped, now.Wipes = w.Wipes, w.Wipes
		// Told before anything writes there again: a runner that starts later
		// must not delete that too.
		now.State = botStopped
		if err := k.tell(ctx, w, *now); err != nil {
			return err
		}
	}
	there, err := place.look(ctx, w.ID)
	if err != nil {
		return err
	}
	places := w.places()
	if !w.On {
		places = 0
	}
	var extra []int
	for n := range there {
		if n > places {
			extra = append(extra, n)
		}
	}
	if err := k.stop(ctx, w, extra); err != nil || !w.On {
		now.State = botStopped
		return err
	}
	for _, n := range extra {
		delete(there, n)
	}
	now.State = botRunning
	for n := 1; n <= places; n++ {
		s, here := there[n]
		if here && !s.Broken && s.Revision == w.Revision && s.Restarts == w.Restarts {
			switch {
			case s.Failing:
				text, err := place.log(ctx, w.ID, n)
				if err != nil {
					return err
				}
				now.State, now.Detail = botFailed, "It ends as soon as it starts.\n"+tail(text, maxDetail-100)
			case !s.Up && now.State == botRunning:
				now.State = botStarting
			}
			continue
		}
		// One that answers is replaced once those before it answer with the same,
		// so that a version that does not work does not take them all.
		if s.Up && now.State != botRunning {
			break
		}
		now.Up = up(there)
		now.Serving = now.Up > 0
		failed := now.State == botFailed
		if err := k.start(ctx, w, n, now); err != nil {
			return err
		}
		if failed {
			now.State = botFailed
		}
		delete(there, n)
	}
	now.Up = up(there)
	now.Serving = now.Up > 0
	return nil
}

// up is how many environments answer.
func up(there map[int]botSight) int {
	n := 0
	for _, s := range there {
		if s.Up {
			n++
		}
	}
	return n
}

// stop ends some environments at the same time: each may take a while.
func (k *keeper) stop(ctx context.Context, w wantedBot, some []int) error {
	failed := make([]error, len(some))
	var all sync.WaitGroup
	for i, n := range some {
		all.Go(func() { failed[i] = k.r.place.stop(ctx, w.ID, n) })
	}
	all.Wait()
	return errors.Join(failed...)
}

// start runs what is wanted in place of what was in an environment, which goes
// on until the new one is built.
func (k *keeper) start(ctx context.Context, w wantedBot, n int, now *botReport) error {
	place := k.r.place
	built, err := place.built(ctx, w)
	if err != nil {
		return err
	}
	if !built {
		now.State = botBuilding
		_ = k.tell(ctx, w, *now)
		if err := k.build(ctx, w); err != nil {
			return err
		}
	}
	now.State = botStarting
	_ = k.tell(ctx, w, *now)
	if err := place.stop(ctx, w.ID, n); err != nil {
		return err
	}
	var key struct {
		Secret string `json:"secret"`
	}
	if err := k.r.server.call(ctx, http.MethodPost, "/runner/bots/"+url.PathEscape(w.ID)+"/key/"+strconv.Itoa(n), nil, &key); err != nil {
		return err
	}
	env := maps.Clone(w.Env)
	if env == nil {
		env = map[string]string{}
	}
	env["AHOY_URL"], env["AHOY_TOKEN"], env["AHOY_CONVERSATIONS"] = k.r.server.base, key.Secret, strconv.Itoa(max(1, w.Conversations))
	if n <= len(w.Places) {
		maps.Copy(env, w.Places[n-1])
	}
	if w.places() == 1 {
		k.r.cli.say("Starting %s\n", w.Handle)
	} else {
		k.r.cli.say("Starting %s, %d of %d\n", w.Handle, n, w.places())
	}
	return place.start(ctx, w, n, env)
}

func (k *keeper) build(ctx context.Context, w wantedBot) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	k.mu.Lock()
	if !k.wanted.same(w) {
		k.mu.Unlock()
		return context.Canceled
	}
	k.drop = cancel
	k.mu.Unlock()
	defer func() {
		k.mu.Lock()
		k.drop = nil
		k.mu.Unlock()
	}()
	k.r.one.Lock()
	defer k.r.one.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	pack, err := k.r.pack(ctx, w)
	if err != nil {
		return err
	}
	defer func() { _ = pack.Close() }()
	k.r.cli.say("Building %s\n", w.Handle)
	return k.r.place.build(ctx, w, pack)
}

// tell reports how the bot is, unless the server already knows.
func (k *keeper) tell(ctx context.Context, w wantedBot, now botReport) error {
	now.Detail = tail(now.Detail, maxDetail)
	if k.told != nil && *k.told == now {
		return nil
	}
	if err := k.r.server.call(ctx, http.MethodPost, "/runner/bots/"+url.PathEscape(w.ID)+"/report", now, nil); err != nil {
		k.told = nil
		return err
	}
	k.told = &now
	return nil
}

func tail(text string, most int) string {
	if len(text) > most {
		text = text[len(text)-most:]
	}
	return strings.ToValidUTF8(text, "")
}

func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return lines[len(lines)-1]
}
