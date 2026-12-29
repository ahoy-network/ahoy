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

// Lines has one connection for each team.
type Lines struct {
	mu   sync.Mutex
	held map[identity.TenantID]*yamux.Session
	shut bool
}

var _ botrun.Line = (*Lines)(nil)

// New returns it without any.
func New() *Lines { return &Lines{held: map[identity.TenantID]*yamux.Session{}} }

// Call is the first line of each stream: what to connect it to.
type Call struct {
	Bot   string `json:"bot"`
	Place int    `json:"place"`
	Port  int    `json:"port"`
}

// Hold uses a connection until it ends, or until another one of the team comes.
func (l *Lines) Hold(ctx context.Context, tenant identity.TenantID, conn net.Conn) {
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
	before := l.held[tenant]
	l.held[tenant] = s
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
	if l.held[tenant] == s {
		delete(l.held, tenant)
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
func (l *Lines) Dial(_ context.Context, tenant identity.TenantID, workspace identity.WorkspaceID, place, port int) (net.Conn, error) {
	l.mu.Lock()
	s := l.held[tenant]
	l.mu.Unlock()
	if s == nil {
		return nil, errx.External("the machine of the bots does not answer")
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
