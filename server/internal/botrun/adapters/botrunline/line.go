// Package botrunline reaches the environments of bots through the connection
// that their runner opened. It is in memory, so the runner and whoever visits a
// page have to reach the same replica.
package botrunline

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"sync"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/botrun"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/hashicorp/yamux"
)

// Lines has one connection for each runner.
type Lines struct {
	places botrun.Places
	mu     sync.Mutex
	held   map[identity.BotRunnerID]*yamux.Session
	shut   bool
}

var _ botrun.Line = (*Lines)(nil)

// New returns it without any.
func New(places botrun.Places) *Lines {
	return &Lines{places: places, held: map[identity.BotRunnerID]*yamux.Session{}}
}

// Call is the first line of each stream: what to connect it to.
type Call struct {
	Bot   string `json:"bot"`
	Place int    `json:"place"`
	Port  int    `json:"port"`
}

// Hold uses a connection until it ends, or until another one of the runner comes.
func (l *Lines) Hold(ctx context.Context, runner identity.BotRunnerID, conn net.Conn) {
	config := yamux.DefaultConfig()
	config.LogOutput = io.Discard
	config.KeepAliveInterval = 20 * time.Second // less than what proxies wait
	config.MaxStreamWindowSize = 1 << 20
	s, err := yamux.Client(conn, config)
	if err != nil {
		_ = conn.Close()
		return
	}
	defer func() { _ = s.Close() }()
	l.mu.Lock()
	if l.shut {
		l.mu.Unlock()
		return
	}
	before := l.held[runner]
	l.held[runner] = s
	l.mu.Unlock()
	if before != nil {
		_ = before.Close()
	}
	select {
	case <-ctx.Done():
	case <-s.CloseChan():
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.held[runner] == s {
		delete(l.held, runner)
	}
}

// Stop ends every connection, and takes no more.
func (l *Lines) Stop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.shut = true
	for _, s := range l.held {
		_ = s.Close()
	}
}

// Dial implements botrun.Line.
func (l *Lines) Dial(ctx context.Context, tenant identity.TenantID, workspace identity.WorkspaceID, place, port int) (net.Conn, error) {
	runner, err := l.places.PlaceOf(ctx, tenant, workspace)
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	s := l.held[runner]
	l.mu.Unlock()
	if s == nil {
		return nil, errx.External("the machine of the bot does not answer")
	}
	stream, err := s.Open()
	if err != nil {
		return nil, errx.Wrap(err, "reach a bot", errx.TypeExternal)
	}
	if err := json.NewEncoder(stream).Encode(Call{Bot: workspace.String(), Place: place, Port: port}); err != nil {
		_ = stream.Close()
		return nil, errx.Wrap(err, "reach a bot", errx.TypeExternal)
	}
	return stream, nil
}
