package botrunhttp_test

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/botrun"
	"github.com/ahoy-network/ahoy/server/internal/botrun/adapters/botrunhttp"
	"github.com/ahoy-network/ahoy/server/internal/botrun/adapters/botrunline"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/coder/websocket"
	"github.com/gofiber/fiber/v3"
	"github.com/hashicorp/yamux"
)

type runners struct {
	botrun.Service
	runner botrun.Runner
}

func (r runners) Authenticate(_ context.Context, secret string) (botrun.Runner, error) {
	if secret != "ahr_good" {
		return botrun.Runner{}, botrun.ErrInvalidSecret()
	}
	return r.runner, nil
}

// places says that every bot is with one runner.
type places struct{ runner botrun.Runner }

func (p places) PlaceOf(_ context.Context, tenant identity.TenantID, _ identity.ProgramID) (identity.BotRunnerID, error) {
	if tenant != p.runner.Tenant {
		return identity.BotRunnerID{}, nil
	}
	return p.runner.ID, nil
}

// TestABotIsReachedThroughItsRunner uses the real server, because taking a
// connection from it is what may fail.
func TestABotIsReachedThroughItsRunner(t *testing.T) {
	runner := botrun.Runner{ID: identity.NewBotRunnerID(), Tenant: identity.NewTenantID()}
	lines := botrunline.New(places{runner})
	// Short, to see that they do not cut what lasts.
	app := fiber.New(fiber.Config{ReadTimeout: 200 * time.Millisecond, WriteTimeout: 200 * time.Millisecond, ErrorHandler: httpx.ErrorHandler(slog.New(slog.DiscardHandler))})
	botrunhttp.New(nil, nil, runners{runner: runner}, lines, time.Second).RegisterRunner(app.Group("/runner"))
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = app.Listener(ln, fiber.ListenConfig{DisableStartupMessage: true}) }()
	t.Cleanup(func() { _ = app.Shutdown() })
	bot := identity.ProgramOf(identity.NewWorkspaceID())

	open := func(secret string) (*yamux.Session, int) {
		ws, res, err := websocket.Dial(t.Context(), "ws://"+ln.Addr().String()+"/runner/pages", &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + secret}}})
		if res != nil && res.Body != nil {
			defer func() { _ = res.Body.Close() }()
		}
		if err != nil {
			if res == nil {
				t.Fatal(err)
			}
			return nil, res.StatusCode
		}
		ws.SetReadLimit(-1)
		s, err := yamux.Server(websocket.NetConn(t.Context(), ws, websocket.MessageBinary), nil)
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			for {
				stream, err := s.Accept()
				if err != nil {
					return
				}
				go func() { _, _ = io.Copy(stream, stream); _ = stream.Close() }()
			}
		}()
		return s, res.StatusCode
	}
	if _, err := lines.Dial(t.Context(), runner.Tenant, bot, 1, 6080); err == nil {
		t.Error("there is no runner yet")
	}
	if _, status := open("ahr_bad"); status != http.StatusUnauthorized {
		t.Errorf("a bad key: %d", status)
	}
	dial := func(tenant identity.TenantID) (net.Conn, error) {
		for end := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			c, err := lines.Dial(t.Context(), tenant, bot, 2, 6080)
			if err == nil || time.Now().After(end) {
				return c, err
			}
		}
	}
	first, status := open("ahr_good")
	if first == nil {
		t.Fatalf("a good key: %d", status)
	}
	c, err := dial(runner.Tenant)
	if err != nil {
		t.Fatal(err)
	}
	from := bufio.NewReader(c)
	if got, _ := from.ReadString('\n'); !strings.Contains(got, `"place":2,"port":6080`) || !strings.Contains(got, bot.String()) {
		t.Errorf("it was told %q", got)
	}
	time.Sleep(500 * time.Millisecond)
	const much = 5 << 20
	go func() { _, _ = c.Write(make([]byte, much)) }()
	if n, err := io.CopyN(io.Discard, from, much); n != much {
		t.Errorf("got %d of it: %v", n, err)
	}
	if _, err := lines.Dial(t.Context(), identity.NewTenantID(), bot, 1, 6080); err == nil {
		t.Error("another team reached it")
	}
	// That of another machine of the team changes nothing here.
	mine, theirs := net.Pipe()
	aside, leave := context.WithCancel(t.Context())
	go lines.Hold(aside, identity.NewBotRunnerID(), mine)
	if c, err := dial(runner.Tenant); err != nil || first.IsClosed() {
		t.Errorf("another machine took its place: %v", err)
	} else {
		_ = c.Close()
	}
	leave()
	_ = theirs.Close()
	// A second one takes the place of the first.
	second, _ := open("ahr_good")
	select {
	case <-first.CloseChan():
	case <-time.After(5 * time.Second):
		t.Fatal("the first goes on")
	}
	if c, err := dial(runner.Tenant); err != nil {
		t.Error(err)
	} else {
		_ = c.Close()
	}
	lines.Stop()
	select {
	case <-second.CloseChan():
	case <-time.After(5 * time.Second):
		t.Error("the second goes on")
	}
	if _, err := lines.Dial(t.Context(), runner.Tenant, bot, 1, 1); err == nil || errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
}
