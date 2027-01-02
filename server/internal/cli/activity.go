package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"
)

// What an agent may be doing.
const (
	doingWork = "working"
	doingWait = "waiting" // for its owner
	doingIdle = "idle"
)

const (
	// lookState is how often the relay looks at what the agent is doing.
	lookState = time.Second
	// noteTimeout is how many seconds Claude Code lets a hook take to note it.
	noteTimeout = 5
)

func isState(s string) bool { return s == doingWork || s == doingWait || s == doingIdle }

// state notes what the agent that started it is doing, for its `ahoy mcp` to
// tell the server. It runs in the way of the agent, so it only writes the note.
// Claude Code reads the exit code of a bad command line as "do not go on", and
// what it prints as something said to the agent: this one gives neither. With
// the state goes where the session is kept, which Claude Code says to its hooks.
func (c *CLI) state(_ context.Context, args []string) error {
	if len(args) != 1 || !isState(args[0]) {
		return fmt.Errorf("say one of %s, %s or %s", doingWork, doingWait, doingIdle)
	}
	agent := c.Parent()
	if agent == 0 {
		return nil // it ended already
	}
	if err := c.note(agent, noteState, args[0]); err != nil {
		return err
	}
	var hook struct {
		Log string `json:"transcript_path"`
	}
	if json.NewDecoder(c.In).Decode(&hook) != nil || !filepath.IsAbs(hook.Log) || strings.ContainsAny(hook.Log, "\r\n") {
		return nil
	}
	return c.note(agent, noteLog, hook.Log)
}

// stateIn returns what the file at path says that the agent is doing.
func stateIn(path string) func() string {
	return func() string {
		raw, _ := read(path)
		return strings.TrimSpace(string(raw))
	}
}

// keepTelling tells the server what the agent is doing: when it changes, when
// the chat enters a workspace, and from time to time for a server that lost it.
// With it goes whether the owner may say something in the middle of a turn.
func (r *relay) keepTelling(ctx context.Context, doing func() string, steers func() bool) {
	told, could, since := "", false, time.Duration(0)
	for {
		if now := doing(); isState(now) && r.started() {
			if entered := r.entered.Swap(false); entered || now != told || steers() != could || since >= beatEvery {
				told, could, since = now, steers(), 0
				if !r.tell(ctx, now, could) {
					since = beatEvery - tryAgain
				}
			}
		}
		if r.cli.Wait(ctx, lookState) != nil {
			return
		}
		since += lookState
	}
}

// tell reports whether the server answered, also when it refused: one that does
// not know of this would refuse again.
func (r *relay) tell(ctx context.Context, state string, steers bool) bool {
	what := map[string]any{"state": state}
	if steers {
		what["steers"] = true
	}
	return r.report(ctx, what)
}

// report is tell with what else the program of a bot says of itself.
func (r *relay) report(ctx context.Context, what map[string]any) bool {
	server, err := r.server()
	if err != nil {
		return true
	}
	err = server.call(ctx, http.MethodPost, "/mcp/activity", what, nil)
	var refused *apiError
	return err == nil || errors.As(err, &refused) && refused.Status < http.StatusInternalServerError
}
