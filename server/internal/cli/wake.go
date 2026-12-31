package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	// lookAgain is how often a waiter looks for its chat, and the least time
	// between two questions to the server.
	lookAgain = 2 * time.Second
	// tryAgain is how long a waiter leaves a server that did not answer well.
	tryAgain = 15 * time.Second
)

// errWake ends the program with the exit code that wakes the agent.
var errWake = errors.New("there is something to wake the agent for")

// waking is what the server says there is to wake an agent for.
type waking struct {
	Items []string `json:"items"`
	Total int      `json:"total"`
	// Direct is one of the items, when it is what the owner wrote to the agent
	// and this machine puts that in the session.
	Direct *direct `json:"direct"`
}

// A chat is known on this machine by the process of its agent, the parent of
// both `ahoy mcp` and `ahoy wait`: agents change the id of a session while it
// is open. Its notes hold the name the server knows the chat by, which
// waiter is the current one, and what the agent is doing.
const (
	noteChat   = "chat"
	noteWaiter = "wait"
	noteState  = "state"
	noteLog    = "log" // where the program keeps the session
)

func (c *CLI) notePath(agent int, kind string) string {
	return filepath.Join(c.Dir, "chats", strconv.Itoa(agent)+"."+kind)
}

func (c *CLI) note(agent int, kind, value string) error {
	if _, err := c.path(); err != nil {
		return err
	}
	return replace(c.notePath(agent, kind), []byte(value+"\n"), 0o600)
}

// noted returns the empty string when there is no such note.
func (c *CLI) noted(agent int, kind string) string {
	raw, err := os.ReadFile(c.notePath(agent, kind))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

// forgetChat removes the notes of a chat, unless another took its place.
func (c *CLI) forgetChat(agent int, chat string) {
	if c.noted(agent, noteChat) != chat {
		return
	}
	_ = os.Remove(c.notePath(agent, noteChat))
	_ = os.Remove(c.notePath(agent, noteWaiter))
	_ = os.Remove(c.notePath(agent, noteState))
	_ = os.Remove(c.notePath(agent, noteLog))
	for _, kind := range []string{noteMod, noteSay, noteSaid, noteRefused} {
		_ = os.Remove(c.notePath(agent, kind))
	}
}

// wait ends when there is something to wake the agent that started it for, and
// says so. The agent runs it in the background and takes its exit code as the
// signal. It ends quietly when the agent does, or when a later one replaces it.
func (c *CLI) wait(ctx context.Context, args []string) error {
	if err := c.parse("wait", args, noFlags); err != nil {
		return err
	}
	if !staysOpen() {
		return nil
	}
	agent, me := c.Parent(), uuid.NewString()
	if err := c.note(agent, noteWaiter, me); err != nil {
		return err
	}
	current := func() bool { return ctx.Err() == nil && c.Parent() == agent && c.noted(agent, noteWaiter) == me }
	for current() {
		pause := lookAgain
		if chat := c.noted(agent, noteChat); chat != "" {
			found, server, err := c.ask(ctx, chat, true)
			switch {
			case err != nil:
				pause = tryAgain
			case found.Direct != nil && c.typesDirect(agent) && c.noted(agent, noteRefused) != found.Direct.Message:
				// `ahoy mcp` puts it in the chat, before anything else. Decided now
				// and not on asking: the plugin may have started in between.
				pause = tryAgain
			case found.Total > 0 && current():
				c.warn("%s\n", wakeText(found.Total))
				// If this is lost the agent is told twice, never not at all.
				_ = server.call(context.WithoutCancel(ctx), http.MethodPost, "/mcp/wake", map[string]any{"items": found.Items}, nil)
				// No hook of Claude Code says that this turn starts. One that waits
				// for its owner goes on waiting.
				if c.noted(agent, noteState) != doingWait {
					_ = c.note(agent, noteState, doingWork)
				}
				return errWake
			}
		}
		if c.Wait(ctx, pause) != nil {
			break
		}
	}
	return nil
}

// staysOpen reports whether the Claude Code that started this one is a chat that
// can be woken. One that a script runs (`claude -p`, the Agent SDK) does not end
// before its hooks do, so a waiter would hang it.
func staysOpen() bool { return !strings.HasPrefix(os.Getenv("CLAUDE_CODE_ENTRYPOINT"), "sdk-") }

// ask waits, as long as the server lets it, for something to wake a chat for.
// With direct it also asks for what the owner wrote.
func (c *CLI) ask(ctx context.Context, chat string, direct bool) (waking, *api, error) {
	have, err := c.load()
	if err != nil {
		return waking{}, nil, err
	}
	server := c.api(have.Server, have.Secret)
	server.chat = chat
	var found waking
	path := "/mcp/wake"
	if direct {
		path += "?direct=1"
	}
	err = server.call(ctx, http.MethodGet, path, nil, &found)
	return found, server, err
}

// keepWaking wakes an agent that takes its notices from `ahoy mcp`, for as long
// as the chat is open. What its owner wrote goes to talk instead, which is nil
// when the program cannot take it.
func (c *CLI) keepWaking(ctx context.Context, chat string, wake func(ctx context.Context, text string) error, talk *talker) {
	for {
		pause := lookAgain
		found, server, err := c.ask(ctx, chat, talk != nil && c.takesDirect())
		switch {
		case err != nil || found.Total == 0:
		case found.Direct != nil && talk.canTake(ctx):
			if err = talk.take(ctx, server, *found.Direct); err != nil && ctx.Err() == nil {
				c.warn("ahoy: a message did not reach the session: %s\n", err)
			}
		default:
			if err = wake(ctx, wakeText(found.Total)); err != nil && ctx.Err() == nil {
				c.warn("ahoy: the agent could not be woken: %s\n", err)
			}
			// Asking again before this is noted would wake it for the same.
			for err == nil && server.call(ctx, http.MethodPost, "/mcp/wake", map[string]any{"items": found.Items}, nil) != nil {
				err = c.Wait(ctx, tryAgain)
			}
		}
		if err != nil {
			pause = tryAgain
		}
		if c.Wait(ctx, pause) != nil {
			return
		}
	}
}

// wakeByFile leaves the notice in a file, which the agent deletes when it takes
// it.
func (c *CLI) wakeByFile(path string) func(context.Context, string) error {
	return func(ctx context.Context, text string) error {
		if err := replace(path, []byte(text), 0o600); err != nil {
			return err
		}
		for {
			if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err := c.Wait(ctx, lookAgain); err != nil {
				_ = os.Remove(path)
				return err
			}
		}
	}
}

// wakeCodex queues the notice in the thread that attached.
func (r *relay) wakeCodex(program string) func(context.Context, string) error {
	return func(ctx context.Context, text string) error {
		r.mu.Lock()
		thread := r.thread
		r.mu.Unlock()
		if thread == "" {
			return errors.New("no thread of Codex has attached to a workspace")
		}
		return r.cli.Exec(ctx, program, "queue", "--thread", thread, "--message", text)
	}
}

// notice reports whether a message attaches the chat to a workspace, and keeps
// the thread of Codex that does: the threads of its subagents may call through
// the same relay.
func (r *relay) notice(m rpc, line []byte) bool {
	if m.Method != "tools/call" {
		return false
	}
	var call struct {
		Params struct {
			Name string `json:"name"`
			Meta struct {
				Thread string `json:"threadId"`
			} `json:"_meta"`
		} `json:"params"`
	}
	if json.Unmarshal(line, &call) != nil || call.Params.Name != "attach_workspace" {
		return false
	}
	if uuid.Validate(call.Params.Meta.Thread) == nil {
		r.mu.Lock()
		r.thread = call.Params.Meta.Thread
		r.mu.Unlock()
	}
	return true
}

// What every notice has, for its session to be shown without it.
const (
	wakeStart  = "You have "
	wakeMiddle = " in Ahoy. "
)

func isWakeText(s string) bool {
	return strings.HasPrefix(s, wakeStart) && len(s) < 400 && strings.Contains(s, wakeMiddle+"Read your inbox with the ahoy inbox tool")
}

// holdsWakeText is isWakeText for a program that says it among words of its own.
func holdsWakeText(s string) bool {
	_, after, ok := strings.Cut(s, wakeStart)
	return ok && strings.Contains(after, wakeMiddle+"Read your inbox with the ahoy inbox tool")
}

// wakeText tells the agent how much there is. What was said it reads itself,
// as something other people wrote.
func wakeText(total int) string {
	what := "a new message"
	if total > 1 {
		what = strconv.Itoa(total) + " new messages"
	}
	return wakeStart + what + wakeMiddle + "Read your inbox with the ahoy inbox tool, answer what needs an answer with send_message, or with prepare_reply what your owner asks you to prepare, and acknowledge what you dealt with."
}
