package cli

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// askAgain is the least time between two questions about who looks.
	askAgain = 200 * time.Millisecond
	// lookShown is how often a session somebody looks at is read.
	lookShown = time.Second
	// patience is how many looks the agent's program has to say which session
	// it is in.
	patience = 5
	// maxBatch is how many bytes of entries go in one request. Proxies commonly
	// take 1 MB.
	maxBatch   = 512 << 10
	maxEntries = 500
)

// How the sessions of this machine can be seen.
const (
	seenShown       = "shown"
	seenOff         = "off"
	seenUnsupported = "unsupported"
	seenUnreadable  = "unreadable"
)

// wantedView is what the owner is looking at; empty when they are not.
type wantedView struct {
	View    string `json:"view"`
	Entries int    `json:"entries"`
}

type sessionUpdate struct {
	View    string  `json:"view"`
	Status  string  `json:"status"`
	Reset   bool    `json:"reset,omitempty"`
	Title   string  `json:"title,omitempty"`
	More    bool    `json:"more,omitempty"`
	Entries []entry `json:"entries,omitempty"`
	Doing   doing   `json:"doing"`
	Talks   []talk  `json:"talks,omitempty"`
}

type doing struct {
	What  string     `json:"what"`
	Text  string     `json:"text,omitempty"`
	Since *time.Time `json:"since,omitempty"`
}

// settings are what the person chose for this machine.
type settings struct {
	ShowSessions bool `json:"show_sessions"`
	// Direct is whether what they write to their own agent in Ahoy goes in its
	// session; nil until `ahoy setup` writes it.
	Direct *bool `json:"direct,omitempty"`
}

func (c *CLI) settingsPath() string { return filepath.Join(c.Dir, "settings.json") }

// settings are all off until `ahoy setup` writes them. It reports whether it
// did.
func (c *CLI) settings() (settings, bool) {
	var s settings
	raw, err := os.ReadFile(c.settingsPath())
	if err != nil || json.Unmarshal(raw, &s) != nil {
		return settings{}, false
	}
	return s, true
}

func (c *CLI) saveSettings(s settings) error {
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return replace(c.settingsPath(), append(raw, '\n'), 0o600)
}

// sessions is how to find the session that a program has open.
type sessions struct {
	// asks is where the program writes which one it is, while it is asked to;
	// empty when it does not have to be asked.
	asks string
	open func() (live, bool)
	log  func(session string) string
	read func() logReader
	// diary is of a bot, and takes the place of all the rest: it has no log, and
	// the person in charge turns this off in its settings.
	diary *diary
}

// rnessSessions are those of rness, whose plugin writes at path.
func (c *CLI) rnessSessions(path string) *sessions {
	return &sessions{
		asks: path,
		open: func() (live, bool) { return readLive(path) },
		log: func(session string) string {
			return filepath.Join(c.Home, ".rness", "sessions", session, "session.v1.jsonl")
		},
		read: newRnessReader,
	}
}

// codexSessions has the thread that attached to a workspace.
func (r *relay) codexSessions() *sessions {
	return &sessions{
		open: func() (live, bool) {
			log := r.cli.codexLog(r.attached())
			return live{Session: log}, log != ""
		},
		log:  func(session string) string { return session },
		read: newCodexReader,
	}
}

// claudeSessions has the session that the hooks of Claude Code noted; nil when
// there is none, as with a program without them.
func (c *CLI) claudeSessions(agent int) *sessions {
	if c.noted(agent, noteLog) == "" {
		return nil
	}
	return &sessions{
		open: func() (live, bool) {
			log := c.noted(agent, noteLog)
			return live{Session: log}, log != ""
		},
		log:  func(session string) string { return session },
		read: newClaudeReader,
	}
}

// watchedPath is the note that asks the agent's program to write at path.
func watchedPath(path string) string { return path + ".watched" }

// keepShowing sends the owner the session of the agent for as long as they look
// at it, and nothing otherwise. The agent's program has sessions that
// cannot be read when from returns nil.
func (r *relay) keepShowing(ctx context.Context, from func() *sessions) {
	var have wantedView
	stop := func() {}
	defer func() { stop() }()
	for {
		pause := askAgain
		if !r.started() {
			pause = lookAgain
		} else if server, err := r.server(); err != nil {
			pause = tryAgain
		} else {
			var wanted wantedView
			if err := server.call(ctx, http.MethodGet, "/mcp/session?have="+url.QueryEscape(have.View), nil, &wanted); err != nil {
				pause = tryAgain
			} else if wanted.View != have.View {
				stop()
				stop, have = func() {}, wanted
				if wanted.View != "" {
					stop = r.show(ctx, from(), wanted)
				}
			}
		}
		if r.cli.Wait(ctx, pause) != nil {
			return
		}
	}
}

func (r *relay) server() (*api, error) {
	have, err := r.from()
	if err != nil {
		return nil, err
	}
	server := r.cli.api(have.Server, have.Secret)
	server.chat = r.chat
	r.mu.Lock()
	server.session = r.at.session
	r.mu.Unlock()
	return server, nil
}

// show sends the session until the function it returns is called, which waits
// for it to end.
func (r *relay) show(ctx context.Context, from *sessions, wanted wantedView) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if from != nil && from.asks != "" {
			defer func() { _ = os.Remove(watchedPath(from.asks)); _ = os.Remove(from.asks) }()
		}
		for {
			// What a request that failed carried is lost, so it starts again. A
			// view that is over ends this from outside.
			err := r.showing(ctx, from, wanted)
			if err == nil {
				return
			}
			pause := lookAgain
			var refused *apiError
			if errors.As(err, &refused) && refused.Status < http.StatusInternalServerError && refused.Status != http.StatusConflict {
				pause = tryAgain
			}
			if r.cli.Wait(ctx, pause) != nil {
				return
			}
		}
	}()
	return func() { cancel(); <-done }
}

// showing sends the session from its last entries on, until it cannot.
func (r *relay) showing(ctx context.Context, from *sessions, wanted wantedView) error {
	send := func(u sessionUpdate) error {
		server, err := r.server()
		if err != nil {
			return err
		}
		u.View = wanted.View
		return server.call(ctx, http.MethodPost, "/mcp/session", u, nil)
	}
	if from != nil && from.diary != nil {
		return r.keepSending(ctx, from.diary.look(wanted.Entries), send)
	}
	chosen, _ := r.cli.settings()
	switch {
	case !chosen.ShowSessions:
		return send(sessionUpdate{Status: seenOff, Reset: true})
	case from == nil:
		return send(sessionUpdate{Status: seenUnsupported, Reset: true})
	}
	if from.asks != "" {
		_ = os.Remove(from.asks) // the program may have written it once more after the last view
		if err := replace(watchedPath(from.asks), nil, 0o600); err != nil {
			return send(sessionUpdate{Status: seenUnreadable, Reset: true})
		}
	}
	v := view{from: from, entries: wanted.Entries}
	return r.keepSending(ctx, v.look, send)
}

// keepSending sends what each look finds, until it cannot.
func (r *relay) keepSending(ctx context.Context, look func() []sessionUpdate, send func(sessionUpdate) error) error {
	for {
		for _, u := range look() {
			if err := send(u); err != nil {
				return err
			}
		}
		if err := r.cli.Wait(ctx, lookShown); err != nil {
			return err
		}
	}
}

// view is what was sent of a session.
type view struct {
	from    *sessions
	entries int

	session string
	log     *sessionLog
	title   string
	doing   doing
	missing int    // looks without a session to read
	status  string // the last one sent
}

// live is which session a program has open, and what it does this moment.
type live struct {
	Session string `json:"session"`
	What    string `json:"what"`
	Text    string `json:"text"`
	Since   int64  `json:"since"` // in seconds
}

// look returns what changed since the last look.
func (v *view) look() []sessionUpdate {
	// It is read before the log: an answer that ends in between is in both, and
	// the other way round it would be in neither.
	now, ok := v.from.open()
	if ok && (v.log == nil || now.Session != v.session) {
		log, found, more, err := openLog(v.from.log(now.Session), v.entries, v.from.read)
		if err == nil {
			v.log, v.session, v.title, v.doing, v.missing, v.status = log, now.Session, log.whole().title, v.doingOf(log, now), 0, seenShown
			out := batches(found)
			out[0].Reset, out[0].More = true, more
			for i := range out {
				out[i].Title, out[i].Doing = v.title, v.doing
			}
			return out
		}
		v.log = nil
	}
	if v.log == nil {
		if v.missing++; v.missing < patience || v.status == seenUnreadable {
			return nil
		}
		v.status = seenUnreadable
		return []sessionUpdate{{Status: seenUnreadable, Reset: true}}
	}
	found, err := v.log.next()
	if err != nil {
		v.log = nil // to start again at the next look
		return nil
	}
	does := v.doing
	if ok {
		does = v.doingOf(v.log, now)
	}
	if len(found) == 0 && v.title == v.log.whole().title && same(does, v.doing) {
		return nil
	}
	v.title, v.doing = v.log.whole().title, does
	out := batches(found)
	for i := range out {
		out[i].Title, out[i].Doing = v.title, v.doing
	}
	return out
}

// readLive reads what the plugin of rness wrote. It reports false when it has
// not, or not the whole of it.
func readLive(path string) (live, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return live{}, false
	}
	var now live
	if json.Unmarshal(raw, &now) != nil || now.Session == "" || filepath.Base(now.Session) != now.Session || strings.HasPrefix(now.Session, ".") {
		return live{}, false
	}
	return now, true
}

func (v *view) doingOf(log *sessionLog, now live) doing {
	switch now.What {
	case "thinking", "writing", "compacting":
	default:
		return doing{}
	}
	out := doing{What: now.What}
	if now.Since > 0 {
		since := time.Unix(now.Since, 0).UTC()
		out.Since = &since
	}
	// One that is already in the log is not being written any more.
	text := strings.TrimSpace(now.Text)
	last := log.whole()
	written := strings.HasPrefix(last.answer, text) && now.Since <= last.since.Unix()
	if text != "" && !written {
		out.Text, _ = clip(text, maxText)
	}
	return out
}

func same(a, b doing) bool {
	return a.What == b.What && a.Text == b.Text && (a.Since == nil) == (b.Since == nil) && (a.Since == nil || a.Since.Equal(*b.Since))
}

// batches splits entries into updates that fit in a request; there is always
// one.
func batches(entries []entry) []sessionUpdate {
	out, size := []sessionUpdate{{Status: seenShown}}, 0
	for _, e := range entries {
		raw, err := json.Marshal(e)
		if err != nil {
			continue
		}
		last := &out[len(out)-1]
		if len(last.Entries) > 0 && (size+len(raw) > maxBatch || len(last.Entries) >= maxEntries) {
			out = append(out, sessionUpdate{Status: seenShown})
			last, size = &out[len(out)-1], 0
		}
		last.Entries, size = append(last.Entries, e), size+len(raw)
	}
	return out
}
