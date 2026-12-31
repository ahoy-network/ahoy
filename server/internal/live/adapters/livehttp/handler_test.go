package livehttp_test

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/live"
	"github.com/ahoy-network/ahoy/server/internal/live/adapters/livehttp"
	"github.com/ahoy-network/ahoy/server/internal/live/livesvc"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teamfake"
	"github.com/gofiber/fiber/v3"
)

type everyone struct{ room.Queries }

func (everyone) PeopleIn(_ context.Context, _ identity.TenantID, _ identity.RoomID, among []identity.UserID) ([]identity.UserID, error) {
	return among, nil
}

type rig struct {
	t      *testing.T
	svc    *livesvc.Service
	app    *fiber.App
	url    string
	tenant identity.TenantID
	here   atomic.Int32
}

// Here counts how often the person is said to be here.
func (r *rig) Here(_ context.Context, tenant identity.TenantID, _ identity.UserID) error {
	if tenant == r.tenant {
		r.here.Add(1)
	}
	return errors.New("the database is down") // the stream goes on
}

// serve listens on a real socket with a write timeout much shorter than the
// stream, as in production.
func serve(t *testing.T, opts livehttp.Options) *rig {
	t.Helper()
	r := &rig{t: t, tenant: identity.NewTenantID(), svc: livesvc.New(nil, everyone{}, teamfake.Guests{}, nil, slog.Default())}
	r.app = fiber.New(fiber.Config{WriteTimeout: 200 * time.Millisecond})
	user := identity.NewUserID()
	api := r.app.Group("/api/v1", func(c fiber.Ctx) error {
		httpx.SetPrincipal(c, identity.Principal{User: user, Tenant: r.tenant})
		return c.Next()
	})
	livehttp.New(r.svc, r, slog.Default(), opts).Register(api, func(permission.Permission) fiber.Handler {
		return func(c fiber.Ctx) error { return c.Next() }
	})
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = r.app.Listener(ln, fiber.ListenConfig{DisableStartupMessage: true}) }()
	t.Cleanup(func() { r.svc.Stop(); _ = r.app.ShutdownWithTimeout(5 * time.Second) })
	r.url = "http://" + ln.Addr().String() + "/api/v1/stream"
	return r
}

// open returns the lines of a stream; the channel closes with it.
func (r *rig) open() (<-chan string, *http.Response) {
	r.t.Helper()
	req, _ := http.NewRequestWithContext(r.t.Context(), http.MethodGet, r.url, nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { _ = res.Body.Close() })
	lines := make(chan string, 1000)
	go func() {
		defer close(lines)
		for s := bufio.NewScanner(res.Body); s.Scan(); {
			lines <- s.Text()
		}
	}()
	return lines, res
}

func (r *rig) until(lines <-chan string, want string) {
	r.t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case got, open := <-lines:
			if !open {
				r.t.Fatalf("the stream ended before %q", want)
			}
			if got == want {
				return
			}
		case <-timeout:
			r.t.Fatalf("timed out waiting for %q", want)
		}
	}
}

func TestStream(t *testing.T) {
	r := serve(t, livehttp.Options{Heartbeat: 50 * time.Millisecond})
	lines, res := r.open()
	if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") || res.Header.Get("X-Accel-Buffering") != "no" {
		t.Fatalf("headers: %d %v", res.StatusCode, res.Header)
	}
	r.until(lines, "event: sync")
	time.Sleep(500 * time.Millisecond) // more than the write timeout
	in := identity.NewRoomID()
	r.svc.Deliver(t.Context(), live.Notice{Tenant: r.tenant, Topic: live.TopicMessages, Room: in, Rev: 7})
	r.until(lines, "event: messages")
	r.until(lines, `data: {"room_id":"`+in.String()+`","rev":7}`)
	r.svc.Deliver(t.Context(), live.Notice{Tenant: r.tenant, Topic: live.TopicRooms})
	r.until(lines, "event: rooms")
	r.svc.Deliver(t.Context(), live.Notice{Tenant: r.tenant, Topic: live.TopicInbox})
	r.until(lines, "event: inbox")
	r.svc.Deliver(t.Context(), live.Notice{Tenant: r.tenant, Topic: live.TopicAgents})
	r.until(lines, "event: agents")
	r.svc.Deliver(t.Context(), live.Notice{Tenant: r.tenant, Topic: live.TopicActivity})
	r.until(lines, "event: activity")
	r.svc.Deliver(t.Context(), live.Notice{Tenant: r.tenant, Topic: live.TopicContext, Room: in})
	r.until(lines, "event: context")
	r.until(lines, "event: alive")
}

func ended(t *testing.T, lines <-chan string) {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case _, open := <-lines:
			if !open {
				return
			}
		case <-timeout:
			t.Fatal("the stream is still open")
		}
	}
}

func TestAnOpenStreamSaysThatThePersonIsHere(t *testing.T) {
	r := serve(t, livehttp.Options{Heartbeat: 20 * time.Millisecond})
	lines, _ := r.open()
	r.until(lines, "event: alive")
	r.until(lines, "event: alive")
	if n := r.here.Load(); n < 2 {
		t.Fatalf("at the start and with every heartbeat, got %d", n)
	}
}

func TestStreamEndsWithItsLifetime(t *testing.T) {
	r := serve(t, livehttp.Options{Lifetime: 100 * time.Millisecond})
	lines, _ := r.open()
	ended(t, lines)
}

func TestShutdownDoesNotWaitForStreams(t *testing.T) {
	r := serve(t, livehttp.Options{})
	lines, _ := r.open()
	r.until(lines, "event: sync")
	r.svc.Stop()
	start := time.Now()
	if err := r.app.ShutdownWithTimeout(5 * time.Second); err != nil || time.Since(start) > 3*time.Second {
		t.Fatalf("shutdown took %v: %v", time.Since(start), err)
	}
	ended(t, lines)
}

// closing counts the subscriptions that ended.
type closing struct {
	live.Queries
	closed chan struct{}
}

type closingSub struct {
	live.Subscription
	closed chan struct{}
}

func (q closing) Subscribe(user identity.UserID, tenants ...identity.TenantID) live.Subscription {
	return closingSub{q.Queries.Subscribe(user, tenants...), q.closed}
}

func (s closingSub) Close() { s.Subscription.Close(); s.closed <- struct{}{} }

func TestABrowserThatLeavesIsForgotten(t *testing.T) {
	svc := livesvc.New(nil, everyone{}, teamfake.Guests{}, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	q := closing{svc, make(chan struct{}, 1)}
	app := fiber.New()
	app.Use(func(c fiber.Ctx) error {
		httpx.SetPrincipal(c, identity.Principal{User: identity.NewUserID(), Tenant: identity.NewTenantID()})
		return c.Next()
	})
	livehttp.New(q, &rig{}, slog.Default(), livehttp.Options{Heartbeat: 20 * time.Millisecond}).Register(app, func(permission.Permission) fiber.Handler {
		return func(c fiber.Ctx) error { return c.Next() }
	})
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = app.Listener(ln, fiber.ListenConfig{DisableStartupMessage: true}) }()
	t.Cleanup(func() { _ = app.ShutdownWithTimeout(5 * time.Second) })
	ctx, leave := context.WithCancel(t.Context())
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+ln.Addr().String()+"/stream", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	leave()
	_ = res.Body.Close()
	select {
	case <-q.closed:
	case <-time.After(5 * time.Second):
		t.Fatal("the subscription is still open")
	}
}
