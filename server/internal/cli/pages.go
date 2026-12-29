package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/hashicorp/yamux"
)

// maxAddress is the most of what a stream says first.
const maxAddress = 1 << 10

// call is what the server wants a stream connected to.
type call struct {
	Bot   string `json:"bot"`
	Place int    `json:"place"`
	Port  int    `json:"port"`
}

// showPages lets the server reach the pages of the bots, through a connection
// that starts here: nothing calls this machine.
func (r *botRunner) showPages(ctx context.Context) {
	for ctx.Err() == nil {
		if err := r.pageLine(ctx); err != nil && ctx.Err() == nil {
			r.cli.warn("ahoy: the pages of the bots: %s; trying again\n", err)
		}
		if r.cli.Wait(ctx, tryAgain) != nil {
			return
		}
	}
}

func (r *botRunner) pageLine(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	begin, done := context.WithTimeout(ctx, 30*time.Second)
	ws, res, err := websocket.Dial(begin, r.server.base+"/runner/pages", &websocket.DialOptions{
		HTTPClient: &http.Client{Transport: r.server.http.Transport},
		HTTPHeader: http.Header{"Authorization": {"Bearer " + r.server.secret}},
	})
	done()
	if res != nil && res.Body != nil {
		defer func() { _ = res.Body.Close() }()
	}
	if err != nil {
		return err
	}
	ws.SetReadLimit(-1) // it is a stream: its messages have no meaning
	config := yamux.DefaultConfig()
	config.LogOutput = io.Discard
	config.KeepAliveInterval = 20 * time.Second // less than what proxies wait
	config.MaxStreamWindowSize = 1 << 20
	line, err := yamux.Server(websocket.NetConn(ctx, ws, websocket.MessageBinary), config)
	if err != nil {
		return err
	}
	defer func() { _ = line.Close() }()
	var all sync.WaitGroup
	defer all.Wait()
	defer cancel() // before the wait
	for {
		stream, err := line.AcceptStreamWithContext(ctx)
		if err != nil {
			return errors.New("the connection ended")
		}
		all.Go(func() { r.connect(ctx, stream) })
	}
}

// connect joins a stream to a port of a bot, until either ends.
func (r *botRunner) connect(ctx context.Context, stream net.Conn) {
	defer func() { _ = stream.Close() }()
	_ = stream.SetReadDeadline(time.Now().Add(30 * time.Second))
	from := bufio.NewReaderSize(stream, maxAddress)
	line, err := from.ReadSlice('\n')
	var to call
	if err != nil || json.Unmarshal(line, &to) != nil || to.Place < 1 || to.Port < 1 || to.Port > 65535 {
		return
	}
	_ = stream.SetReadDeadline(time.Time{})
	r.mu.Lock()
	known := r.bots[to.Bot] != nil
	r.mu.Unlock()
	if !known {
		return
	}
	far, err := r.place.dial(ctx, to.Bot, to.Place, to.Port)
	if err != nil {
		r.cli.warn("ahoy: a page could not be reached: %s\n", err)
		return
	}
	go func() {
		_, _ = io.Copy(far, from)
		_ = far.Close()
	}()
	_, _ = io.Copy(stream, far)
	_ = far.Close()
}
