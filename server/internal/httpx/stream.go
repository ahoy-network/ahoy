package httpx

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net"
	"time"

	"github.com/gofiber/fiber/v3"
)

const (
	streamHeartbeat    = 20 * time.Second
	streamLifetime     = 10 * time.Minute
	streamWriteTimeout = 15 * time.Second
)

// StreamOptions are the times of a stream. Zero means the default.
type StreamOptions struct {
	// Heartbeat keeps proxies from closing a quiet stream, finds the ones whose
	// browser left, and lets the browser notice that it stopped hearing.
	// It must be shorter than the server's write timeout.
	Heartbeat time.Duration
	// Lifetime ends the stream; the browser reconnects by itself, which checks
	// its session again.
	Lifetime time.Duration
}

// Stream is a source of server-sent events.
type Stream struct {
	StreamOptions
	Ready <-chan struct{}       // receives when Write has something to write
	Done  <-chan struct{}       // is closed when the stream has to end
	Write func(w *bufio.Writer) // writes what is pending, with WriteEvent
	Alive func()                // runs at the start and after every heartbeat that could be sent, if there is one
	Close func()                // runs once the stream ended
}

// SendStream answers with the events of s until the browser leaves, s is done
// or its time is up.
func SendStream(c fiber.Ctx, s Stream) error {
	if s.Heartbeat == 0 {
		s.Heartbeat = streamHeartbeat
	}
	if s.Lifetime == 0 {
		s.Lifetime = streamLifetime
	}
	c.Set(fiber.HeaderContentType, "text/event-stream")
	c.Set(fiber.HeaderCacheControl, "no-cache")
	c.Set("X-Accel-Buffering", "no") // nginx passes each event at once
	conn := c.RequestCtx().Conn()
	// c is not valid inside: the handler has already returned.
	return c.SendStreamWriter(func(w *bufio.Writer) {
		defer s.Close()
		s.run(w, conn)
	})
}

func (s Stream) run(w *bufio.Writer, conn net.Conn) {
	// Streams opened together, as after a deploy, do not end together.
	end := time.NewTimer(s.Lifetime + rand.N(s.Lifetime/5+1))
	defer end.Stop()
	beat := time.NewTicker(s.Heartbeat)
	defer beat.Stop()
	_, _ = w.WriteString("retry: 1000\n\n")
	alive := s.Alive
	if alive == nil {
		alive = func() {}
	}
	alive()
	for {
		beating := false
		select {
		case <-s.Done:
			return
		case <-end.C:
			return
		case <-beat.C:
			WriteEvent(w, "alive", struct{}{})
			beating = true
		case <-s.Ready:
			s.Write(w)
		}
		// The server's write timeout counts from the start of the response.
		if conn.SetWriteDeadline(time.Now().Add(streamWriteTimeout+s.Heartbeat)) != nil || w.Flush() != nil {
			return
		}
		if beating {
			alive()
		}
	}
}

// WriteEvent writes one event with data as JSON.
func WriteEvent(w *bufio.Writer, name string, data any) {
	raw, _ := json.Marshal(data)
	_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, raw)
}
