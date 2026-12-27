package livepg_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/live"
	"github.com/ahoy-network/ahoy/server/internal/live/adapters/livepg"
)

type receiver struct {
	notices chan live.Notice
	resyncs chan struct{}
}

func (r *receiver) Deliver(_ context.Context, n live.Notice) { r.notices <- n }
func (r *receiver) Resync()                                  { r.resyncs <- struct{}{} }

func wait[T any](t *testing.T, what string, c <-chan T) T {
	t.Helper()
	select {
	case v := <-c:
		return v
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
		panic("unreachable")
	}
}

func TestNoticesReachEveryReplica(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx, stop := context.WithCancel(t.Context())
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	var replicas []*receiver
	done := make(chan struct{}, 2)
	for range 2 {
		r := &receiver{notices: make(chan live.Notice, 100), resyncs: make(chan struct{}, 100)}
		replicas = append(replicas, r)
		go func() { livepg.Listen(ctx, pool, r, log); done <- struct{}{} }()
	}
	t.Cleanup(func() {
		stop()
		wait(t, "a listener to stop", done)
		wait(t, "the other listener to stop", done)
	})
	for _, r := range replicas {
		wait(t, "the listener to start", r.resyncs)
	}

	announcer := livepg.NewAnnouncer(pool)
	tenant := identity.NewTenantID()
	// heard skips what tests in other schemas of the database announce.
	heard := func(r *receiver) live.Notice {
		t.Helper()
		for {
			if n := wait(t, "a notice", r.notices); n.Tenant == tenant {
				return n
			}
		}
	}
	announce := func(rev int64) live.Notice {
		t.Helper()
		n := live.Notice{Tenant: tenant, Topic: live.TopicMessages, Room: identity.NewRoomID(), Rev: rev, Users: []identity.UserID{identity.NewUserID()}}
		if err := announcer.Announce(ctx, n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// One that is rolled back is never heard.
	failed := errors.New("no")
	if err := database.NewRunner(pool).Do(ctx, func(ctx context.Context) error {
		if err := announcer.Announce(ctx, live.Notice{Tenant: tenant, Topic: live.TopicRooms}); err != nil {
			return err
		}
		return failed
	}); !errors.Is(err, failed) {
		t.Fatal(err)
	}
	n := announce(1)
	for _, r := range replicas {
		if got := heard(r); !reflect.DeepEqual(got, n) {
			t.Fatalf("got %+v, want %+v", got, n)
		}
	}

	// Postgres drops the listening connections: they come back and say so.
	if _, err := pool.Exec(ctx, `SELECT pg_terminate_backend(pid) FROM pg_stat_activity
		WHERE query = 'LISTEN "ahoy_live"' AND datname = current_database() AND pid <> pg_backend_pid()`); err != nil {
		t.Fatal(err)
	}
	for _, r := range replicas {
		wait(t, "the listener to come back", r.resyncs)
	}
	n = announce(2)
	for _, r := range replicas {
		if got := heard(r); !reflect.DeepEqual(got, n) {
			t.Fatalf("after reconnecting: got %+v, want %+v", got, n)
		}
	}
}
