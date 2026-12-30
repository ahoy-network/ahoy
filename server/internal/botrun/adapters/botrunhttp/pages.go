package botrunhttp

import (
	"bufio"
	"cmp"
	"context"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/coder/websocket"
	"github.com/gofiber/fiber/v3"
)

// stillEvery is how often the credential of a runner that holds a connection
// is checked again.
const stillEvery = 15 * time.Second

// Lines keeps the connection through which the environments of the bots of a
// runner are reached.
type Lines interface {
	// Hold uses it until it ends, or until another one of the runner comes.
	Hold(ctx context.Context, runner identity.BotRunnerID, conn net.Conn)
}

// pages takes the connection of a runner, which is a WebSocket because that is
// what proxies let through.
func (h *Handler) pages(c fiber.Ctx) error {
	r, err := h.caller(c)
	if err != nil {
		return err
	}
	asked := &http.Request{Method: http.MethodGet, ProtoMajor: 1, ProtoMinor: 1, Host: strings.Clone(c.Host()), Header: http.Header{}}
	for _, name := range []string{"Connection", "Upgrade", "Sec-WebSocket-Version", "Sec-WebSocket-Key", "Sec-WebSocket-Protocol"} {
		asked.Header.Set(name, strings.Clone(c.Get(name))) // the request is used again after it ends
	}
	if !strings.EqualFold(asked.Header.Get("Upgrade"), "websocket") {
		return errx.Validation("this is only for a runner of bots")
	}
	secret := strings.Clone(strings.TrimPrefix(c.Get(fiber.HeaderAuthorization), "Bearer "))
	c.RequestCtx().HijackSetNoResponse(true)
	c.RequestCtx().Hijack(func(raw net.Conn) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		ws, err := websocket.Accept(&handshake{conn: closable{raw}, header: http.Header{}}, asked, nil)
		if err != nil {
			return
		}
		ws.SetReadLimit(-1) // it is a stream: its messages have no meaning
		go func() {
			defer cancel()
			for look := time.NewTicker(stillEvery); ; {
				select {
				case <-ctx.Done():
					look.Stop()
					return
				case <-look.C:
				}
				if now, err := h.service.Authenticate(ctx, secret); err != nil || now.ID != r.ID {
					return
				}
			}
		}()
		h.lines.Hold(ctx, r.ID, websocket.NetConn(ctx, ws, websocket.MessageBinary))
	})
	return nil
}

// closable closes a hijacked connection at once. By itself, fasthttp does it
// only when the handler returns, and the handler waits for a read that nothing
// else would end.
type closable struct{ net.Conn }

func (c closable) Close() error {
	if under, ok := c.Conn.(interface{ UnsafeConn() net.Conn }); ok {
		return under.UnsafeConn().Close()
	}
	return c.Conn.Close()
}

// handshake answers over a connection that no longer belongs to the server.
type handshake struct {
	conn   net.Conn
	header http.Header
	status int
}

func (w *handshake) Header() http.Header { return w.header }

func (w *handshake) WriteHeader(status int) { w.status = status }

func (w *handshake) Write(p []byte) (int, error) {
	if err := w.answer(); err != nil {
		return 0, err
	}
	return w.conn.Write(p)
}

// Hijack implements http.Hijacker.
func (w *handshake) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return w.conn, bufio.NewReadWriter(bufio.NewReader(w.conn), bufio.NewWriter(w.conn)), w.answer()
}

func (w *handshake) answer() error {
	if w.header == nil {
		return nil
	}
	out := bufio.NewWriter(w.conn)
	status := cmp.Or(w.status, http.StatusOK)
	_, _ = out.WriteString("HTTP/1.1 " + strconv.Itoa(status) + " " + http.StatusText(status) + "\r\n")
	_ = w.header.Write(out)
	_, _ = out.WriteString("\r\n")
	w.header = nil
	return out.Flush()
}
