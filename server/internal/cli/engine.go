package cli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// maxOpen is how many conversations a program keeps in memory. The others
	// are opened again when somebody writes in them.
	maxOpen = 32
	// maxKept is how many conversations the bot can go on with.
	maxKept = 1000
)

// engine runs the program that thinks for the bot. It has one session per
// conversation, and starts the program again when it ends.
type engine struct {
	command []string
	mode    string // the session mode to choose, if any
	dir     string // where it works
	env     []string
	notes   string // the file with the sessions
	say     func(line string)
	refused func(what string)
	diary   *diary

	// steps hears, by session of the program, that one of its tools ended.
	steps sync.Map

	mu   sync.Mutex
	at   *acp
	open map[string]*sitting
	kept map[string]kept
}

// sitting is a conversation the running program has open.
type sitting struct {
	at      *acp
	session string
	tools   []mcpAddress
	busy    bool
	used    time.Time
}

// kept is what is needed to go on with a conversation.
type kept struct {
	Session string    `json:"session"`
	Used    time.Time `json:"used"`
}

// mcpAddress is where a session finds some of its tools. Another mark says that
// they are not the same ones any more.
type mcpAddress struct{ Name, URL, Secret, Mark string }

func servers(at []mcpAddress) []any {
	out := make([]any, len(at))
	for i, a := range at {
		out[i] = map[string]any{
			"type": "http", "name": a.Name, "url": a.URL,
			"headers": []any{map[string]any{"name": "Authorization", "value": "Bearer " + a.Secret}},
		}
	}
	return out
}

func newEngine(command []string, dir string, env []string, notes string) *engine {
	h := &engine{command: command, dir: dir, env: env, notes: notes, diary: newDiary(), open: map[string]*sitting{}, kept: map[string]kept{}}
	if raw, err := os.ReadFile(notes); err == nil {
		_ = json.Unmarshal(raw, &h.kept) // without them the conversations start again
	}
	return h
}

// started returns the running program, which it starts when there is none.
func (h *engine) started(ctx context.Context) (*acp, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.at != nil && h.at.running() {
		return h.at, nil
	}
	at, err := startACP(ctx, h.command, h.dir, h.env, h.say, h.refused, h.hear)
	if err != nil {
		return nil, err
	}
	if !at.can.MCP.HTTP {
		at.end()
		return nil, errors.New("the program of the bot does not take MCP servers over HTTP, so it could not answer")
	}
	h.at, h.open = at, map[string]*sitting{}
	return at, nil
}

// hear takes what the program says of a turn while it works.
func (h *engine) hear(session string, update json.RawMessage) {
	h.diary.update(session, update)
	if heard, ok := h.steps.Load(session); ok && endsTool(update) {
		heard.(func())()
	}
}

// endsTool reports whether an update says that a tool ended. What the program
// was told before that is in front of its model from then on.
func endsTool(update json.RawMessage) bool {
	var u acpUpdate
	return json.Unmarshal(update, &u) == nil && u.What == "tool_call_update" && (u.Status == "completed" || u.Status == "failed")
}

// steers reports whether the running program takes messages in a turn.
func (h *engine) steers() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.at != nil && h.at.steers
}

// seat returns the session that a conversation has open, if any.
func (h *engine) seat(conversation string) (*acp, string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if s := h.open[conversation]; s != nil {
		return s.at, s.session
	}
	return nil, ""
}

func (h *engine) stop() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.at != nil {
		h.at.end()
	}
}

// sit returns the session of a conversation, and whether it knows nothing yet.
// tools says where it finds its tools: a session with others is opened again, if
// the program can go on with it. Two calls for one conversation never overlap.
func (h *engine) sit(ctx context.Context, conversation string, tools []mcpAddress) (s *sitting, fresh bool, err error) {
	at, err := h.started(ctx)
	if err != nil {
		return nil, false, err
	}
	h.mu.Lock()
	s, before := h.open[conversation], h.kept[conversation].Session
	stale := s != nil && at.goesOn() != "" && !slices.Equal(s.tools, tools)
	if stale {
		delete(h.open, conversation)
		before = s.session
	} else if s != nil {
		s.busy = true
	}
	h.mu.Unlock()
	if s != nil && !stale {
		return s, false, nil
	}
	if stale && offered(at.can.Session.Close) {
		_ = at.call(ctx, "session/close", map[string]any{"sessionId": s.session}, nil)
	}
	in := map[string]any{"cwd": h.dir, "mcpServers": servers(tools)}
	session := ""
	if method := at.goesOn(); before != "" && method != "" {
		in["sessionId"] = before
		if at.call(ctx, method, in, nil) == nil {
			session = before
		}
		delete(in, "sessionId")
	}
	if session == "" {
		var made struct {
			ID string `json:"sessionId"`
		}
		if err := at.call(ctx, "session/new", in, &made); err != nil {
			return nil, false, err
		}
		session, fresh = made.ID, true
	}
	if h.mode != "" {
		if err := at.call(ctx, "session/set_mode", map[string]any{"sessionId": session, "modeId": h.mode}, nil); err != nil {
			return nil, false, err
		}
	}
	s = &sitting{at: at, session: session, tools: tools, busy: true}
	h.mu.Lock()
	h.open[conversation] = s
	h.mu.Unlock()
	return s, fresh, nil
}

// goesOn is the method that opens an earlier session, if the program has one.
func (a *acp) goesOn() string {
	switch {
	case offered(a.can.Session.Resume):
		return "session/resume"
	case a.can.LoadSession:
		return "session/load"
	}
	return ""
}

// rise ends what sit began. A session that failed is not kept in memory.
func (h *engine) rise(ctx context.Context, conversation string, s *sitting, failed bool) error {
	now := time.Now().UTC()
	h.mu.Lock()
	defer h.mu.Unlock()
	s.busy, s.used = false, now
	if failed && h.open[conversation] == s {
		delete(h.open, conversation)
	}
	h.kept[conversation] = kept{Session: s.session, Used: now}
	for len(h.kept) > maxKept {
		delete(h.kept, oldest(h.kept, func(k kept) (time.Time, bool) { return k.Used, true }))
	}
	if len(h.open) > maxOpen {
		if idle := oldest(h.open, func(s *sitting) (time.Time, bool) { return s.used, !s.busy }); idle != "" {
			left := h.open[idle]
			delete(h.open, idle)
			if offered(left.at.can.Session.Close) {
				go func() { _ = left.at.call(ctx, "session/close", map[string]any{"sessionId": left.session}, nil) }()
			}
		}
	}
	raw, err := json.Marshal(h.kept)
	if err != nil {
		return err
	}
	return replace(h.notes, raw, 0o600)
}

func oldest[T any](of map[string]T, used func(T) (time.Time, bool)) string {
	first, at := "", time.Time{}
	for key, v := range of {
		if t, may := used(v); may && (first == "" || t.Before(at)) {
			first, at = key, t
		}
	}
	return first
}

// engineEnv is the environment for the program of the bot. What Ahoy gave the
// container is for this one only.
func engineEnv(environ []string, home string) []string {
	out := slices.DeleteFunc(slices.Clone(environ), func(v string) bool {
		return strings.HasPrefix(v, "AHOY_") || strings.HasPrefix(v, "HOME=")
	})
	return append(out, "HOME="+home)
}

// skillFolders are where programs look for skills in the folder they work in.
var skillFolders = []string{".agents", ".claude", ".rness"}

// furnish leaves the instructions and skills of the bot where its program looks
// for them, and what its image brings for the home of the program in it. It is
// done on every start, so another version of the image takes effect, and what
// the bot may have changed in them does not stay.
func furnish(bot, image, work, home string) error {
	for _, dir := range []string{work, home} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	if info, err := os.Stat(image); err == nil && info.IsDir() {
		if err := copyOver(image, home); err != nil {
			return err
		}
	}
	link := func(from, to string) error {
		if err := os.RemoveAll(to); err != nil {
			return err
		}
		if _, err := os.Stat(from); errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
			return err
		}
		return os.Symlink(from, to)
	}
	guide := filepath.Join(bot, "AGENTS.md")
	for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
		if err := link(guide, filepath.Join(work, name)); err != nil {
			return err
		}
	}
	for _, dir := range skillFolders {
		if err := link(filepath.Join(bot, "skills"), filepath.Join(work, dir, "skills")); err != nil {
			return err
		}
	}
	return nil
}

// copyOver copies the files of a folder into another, over the ones with the
// same name.
func copyOver(from, to string) error {
	return filepath.WalkDir(from, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		into := filepath.Join(to, rel)
		if d.IsDir() {
			return os.MkdirAll(into, 0o700)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return replace(into, raw, info.Mode().Perm()|0o600)
	})
}
