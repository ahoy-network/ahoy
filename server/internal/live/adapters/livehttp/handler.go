// Package livehttp exposes live notices as server-sent events.
package livehttp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/live"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/gofiber/fiber/v3"
)

// Options are the times of a stream. Zero means the default.
type Options struct {
	// Heartbeat keeps proxies from closing a quiet stream, finds the ones whose
	// browser left, and lets the browser notice that it stopped hearing.
	// It must be shorter than the server's write timeout.
	Heartbeat time.Duration
	// Lifetime ends the stream; the browser reconnects by itself, which checks
	// its session again.
	Lifetime time.Duration
}

const writeTimeout = 15 * time.Second

// Handler serves GET /stream.
type Handler struct {
	queries live.Queries
	opts    Options
}

// New builds the handler.
func New(queries live.Queries, opts Options) *Handler {
	if opts.Heartbeat == 0 {
		opts.Heartbeat = 20 * time.Second
	}
	if opts.Lifetime == 0 {
		opts.Lifetime = 10 * time.Minute
	}
	return &Handler{queries: queries, opts: opts}
}

// Register mounts the route on an authenticated router (e.g. /api/v1).
func (h *Handler) Register(r fiber.Router, guard httpx.Guard) {
	r.Get("/stream", guard(permission.RoomRead), h.stream)
}

// Messages is the data of a "messages" event: the conversation of the room
// reached that revision.
type Messages struct {
	RoomID string `json:"room_id"`
	Rev    int64  `json:"rev"`
}

func (h *Handler) stream(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	c.Set(fiber.HeaderContentType, "text/event-stream")
	c.Set(fiber.HeaderCacheControl, "no-cache")
	c.Set("X-Accel-Buffering", "no") // nginx passes each event at once
	conn := c.RequestCtx().Conn()
	sub := h.queries.Subscribe(p.Tenant, p.User)
	// c is not valid inside: the handler has already returned.
	return c.SendStreamWriter(func(w *bufio.Writer) {
		defer sub.Close()
		h.run(w, conn, sub)
	})
}

// run writes until the browser leaves, the server stops or the time is up.
func (h *Handler) run(w *bufio.Writer, conn net.Conn, sub live.Subscription) {
	// Streams opened together, as after a deploy, do not end together.
	end := time.NewTimer(h.opts.Lifetime + rand.N(h.opts.Lifetime/5+1))
	defer end.Stop()
	beat := time.NewTicker(h.opts.Heartbeat)
	defer beat.Stop()
	_, _ = w.WriteString("retry: 1000\n\n")
	for {
		select {
		case <-sub.Done():
			return
		case <-end.C:
			return
		case <-beat.C:
			event(w, "alive", struct{}{})
		case <-sub.Ready():
			write(w, sub.Take())
		}
		// The server's write timeout counts from the start of the response.
		if conn.SetWriteDeadline(time.Now().Add(writeTimeout+h.opts.Heartbeat)) != nil || w.Flush() != nil {
			return
		}
	}
}

func write(w *bufio.Writer, s live.Signals) {
	if s.Sync {
		event(w, "sync", struct{}{})
		return // it covers the rest
	}
	if s.Rooms {
		event(w, "rooms", struct{}{})
	}
	if s.Inbox {
		event(w, "inbox", struct{}{})
	}
	if s.Context {
		event(w, "context", struct{}{})
	}
	if s.Agents {
		event(w, "agents", struct{}{})
	}
	if s.Activity {
		event(w, "activity", struct{}{})
	}
	for room, rev := range s.Messages {
		event(w, "messages", Messages{RoomID: room.String(), Rev: rev})
	}
}

func event(w *bufio.Writer, name string, data any) {
	raw, _ := json.Marshal(data)
	_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, raw)
}
