package cli

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

const (
	// codexAnswers is how long the background process of Codex may take to accept
	// a connection.
	codexAnswers = 5 * time.Second
	// maxCodexMessage is the longest message read from it.
	maxCodexMessage = 16 << 20
)

// codexMessage is what is read of the messages of Codex's background process:
// that a thread changed, and the answer to thread/read.
type codexMessage struct {
	Method string `json:"method"`
	Params struct {
		Thread string      `json:"threadId"`
		Status codexStatus `json:"status"`
	} `json:"params"`
	Result struct {
		Thread struct {
			ID     string      `json:"id"`
			Status codexStatus `json:"status"`
		} `json:"thread"`
	} `json:"result"`
}

type codexStatus struct {
	Type  string   `json:"type"`
	Flags []string `json:"activeFlags"`
}

// state returns the empty string for a thread that this process does not run.
func (s codexStatus) state() string {
	switch s.Type {
	case "active":
		if slices.Contains(s.Flags, "waitingOnApproval") || slices.Contains(s.Flags, "waitingOnUserInput") {
			return doingWait
		}
		return doingWork
	case "idle", "systemError":
		return doingIdle
	default:
		return ""
	}
}

func (c *CLI) codexHome() string {
	if home := os.Getenv("CODEX_HOME"); home != "" {
		return home
	}
	return filepath.Join(c.Home, ".codex")
}

// codexSocket is where the background process of Codex listens. The path is a
// link to a shorter one, and the system limits how long the address may be.
func (c *CLI) codexSocket() string {
	path := filepath.Join(c.codexHome(), "app-server-control", "app-server-control.sock")
	if short, err := filepath.EvalSymlinks(path); err == nil {
		return short
	}
	return path
}

// callCodex connects to the background process of Codex, as a program that can
// do what can says.
func (c *CLI) callCodex(ctx context.Context, can map[string]bool) (codex *websocket.Conn, hangUp func(), err error) {
	at := c.codexSocket()
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", at)
	}}}
	ctx, cancel := context.WithTimeout(ctx, codexAnswers)
	defer cancel()
	codex, answer, err := websocket.Dial(ctx, "ws://localhost/", &websocket.DialOptions{HTTPClient: client})
	if answer != nil && answer.Body != nil {
		defer func() { _ = answer.Body.Close() }()
	}
	if err != nil {
		client.CloseIdleConnections()
		return nil, nil, err
	}
	hangUp = func() { _ = codex.CloseNow(); client.CloseIdleConnections() }
	codex.SetReadLimit(maxCodexMessage)
	hello := map[string]any{"clientInfo": map[string]string{"name": "ahoy", "version": Version}}
	if can != nil {
		hello["capabilities"] = can
	}
	for _, m := range []map[string]any{{"id": 1, "method": "initialize", "params": hello}, {"method": "initialized"}} {
		if err := wsjson.Write(ctx, codex, m); err != nil {
			hangUp()
			return nil, nil, err
		}
	}
	return codex, hangUp, nil
}

// keepFollowing keeps what the thread that attached is doing. It says nothing
// when it cannot know, as in a Codex without its background process.
func (r *relay) keepFollowing(ctx context.Context) {
	for {
		pause := lookState
		if r.attached() != "" {
			_ = r.follow(ctx)
			pause = tryAgain
		}
		if r.cli.Wait(ctx, pause) != nil {
			return
		}
	}
}

// follow listens to the background process of Codex until it goes. It only
// asks about the thread: it does not join it, so Codex shows and closes it as
// if nobody were listening.
func (r *relay) follow(ctx context.Context) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	codex, hangUp, err := r.cli.callCodex(ctx, nil)
	if err != nil {
		return err
	}
	defer hangUp()
	go func() {
		defer stop()
		asked := ""
		for id := 2; ; {
			if now := r.attached(); now != asked {
				if wsjson.Write(ctx, codex, map[string]any{"id": id, "method": "thread/read", "params": map[string]string{"threadId": now}}) != nil {
					return
				}
				asked = now
				id++
			}
			if r.cli.Wait(ctx, lookState) != nil {
				return
			}
		}
	}()
	changed := "" // the last thread that said so: an answer may be older
	for {
		_, raw, err := codex.Read(ctx)
		if err != nil {
			return err
		}
		var m codexMessage
		if json.Unmarshal(raw, &m) != nil {
			continue // another message, with another shape
		}
		switch thread := r.attached(); {
		case m.Method == "thread/status/changed" && m.Params.Thread == thread:
			changed = thread
			r.heard(m.Params.Status)
		case m.Method == "" && m.Result.Thread.ID == thread && changed != thread:
			r.heard(m.Result.Thread.Status)
		}
	}
}

// attached returns the thread of Codex that attached to a workspace.
func (r *relay) attached() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.thread
}

func (r *relay) heard(s codexStatus) {
	state := s.state()
	r.doing.Store(&state)
}

// codexState returns the empty string when it is not known.
func (r *relay) codexState() string {
	if state := r.doing.Load(); state != nil {
		return *state
	}
	return ""
}
