package eventpg_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/event/eventpg"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ctx = context.Background()

type rig struct {
	pool *pgxpool.Pool
	bus  *event.Bus
	pub  *eventpg.Publisher
	disp *eventpg.Dispatcher
}

func newRig(t *testing.T) *rig {
	t.Helper()
	pool, bus := dbtest.Pool(t), &event.Bus{}
	return &rig{pool: pool, bus: bus, pub: eventpg.NewPublisher(bus),
		disp: eventpg.NewDispatcher(pool, bus, slog.New(slog.NewTextHandler(io.Discard, nil)))}
}

func newEvent() event.Event {
	tenant := identity.NewTenantID()
	return event.New("x.done", 1, tenant, event.Actor{Tenant: tenant, User: identity.NewUserID()},
		event.Subject{Kind: "x", ID: "1"}, "Did x", time.Now().UTC().Truncate(time.Microsecond), map[string]int{"n": 1})
}

func (r *rig) publish(t *testing.T, events ...event.Event) {
	t.Helper()
	if err := database.NewRunner(r.pool).Do(ctx, func(ctx context.Context) error { return r.pub.Publish(ctx, events...) }); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) drain(t *testing.T) int {
	t.Helper()
	n, err := r.disp.Drain(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func (r *rig) exec(t *testing.T, sql string) {
	t.Helper()
	if _, err := r.pool.Exec(ctx, sql); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) count(t *testing.T, sql string) int {
	t.Helper()
	var n int
	if err := r.pool.QueryRow(ctx, sql).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPublishSharesTheCallersTransaction(t *testing.T) {
	r := newRig(t)
	if err := r.pub.Publish(ctx, newEvent()); err == nil {
		t.Fatal("publishing outside a transaction must fail")
	}
	boom := errors.New("boom")
	err := database.NewRunner(r.pool).Do(ctx, func(ctx context.Context) error {
		if err := r.pub.Publish(ctx, newEvent()); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) || r.count(t, `SELECT count(*) FROM outbox`) != 0 {
		t.Fatalf("a rolled back write must leave no event: %v", err)
	}
}

func TestDeliversOnceInOrderToEverySubscriber(t *testing.T) {
	r := newRig(t)
	var a, b []event.Event
	event.SubscribeAll(r.bus, "a", func(_ context.Context, e event.Event) error { a = append(a, e); return nil })
	event.SubscribeAll(r.bus, "b", func(_ context.Context, e event.Event) error { b = append(b, e); return nil })
	first, second := newEvent(), newEvent()
	r.publish(t, first, second)

	if n := r.drain(t); n != 4 {
		t.Fatalf("delivered %d, want 4", n)
	}
	if n := r.drain(t); n != 0 {
		t.Fatalf("delivered again: %d", n)
	}
	for _, got := range [][]event.Event{a, b} {
		if len(got) != 2 || got[0].ID != first.ID || got[1].ID != second.ID {
			t.Fatalf("order: %+v", got)
		}
	}
	if got := a[0]; got.Tenant != first.Tenant || got.Actor != first.Actor || got.Type != first.Type || got.Version != 1 ||
		got.Subject != first.Subject || got.Summary != first.Summary || !got.OccurredAt.Equal(first.OccurredAt) {
		t.Fatalf("round trip: %+v, want %+v", got, first)
	}
}

func TestAFailingSubscriberIsRolledBackAndRetriedAlone(t *testing.T) {
	r := newRig(t)
	r.exec(t, `CREATE TABLE notes (body text)`)
	fail, healthy := true, 0
	event.SubscribeAll(r.bus, "flaky", func(ctx context.Context, _ event.Event) error {
		if _, err := database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO notes VALUES ('x')`); err != nil {
			return err
		}
		if fail {
			panic("bug")
		}
		return nil
	})
	event.SubscribeAll(r.bus, "healthy", func(context.Context, event.Event) error { healthy++; return nil })
	r.publish(t, newEvent())

	if n := r.drain(t); n != 1 || healthy != 1 {
		t.Fatalf("the healthy subscriber is unaffected: delivered=%d healthy=%d", n, healthy)
	}
	if n := r.count(t, `SELECT count(*) FROM notes`); n != 0 {
		t.Fatalf("writes of a failed handler must roll back, found %d", n)
	}
	if n := r.count(t, `SELECT count(*) FROM outbox_deliveries WHERE subscriber = 'flaky' AND status = 'pending'
		AND attempts = 1 AND next_at > now() AND last_error LIKE '%bug%'`); n != 1 {
		t.Fatal("the failure must be recorded and scheduled for later")
	}

	fail = false
	r.exec(t, `UPDATE outbox_deliveries SET next_at = now()`)
	if n := r.drain(t); n != 1 || healthy != 1 || r.count(t, `SELECT count(*) FROM notes`) != 1 {
		t.Fatalf("retry: delivered=%d healthy=%d", n, healthy)
	}
}

func TestGivesUpAfterTheLastAttempt(t *testing.T) {
	r := newRig(t)
	event.SubscribeAll(r.bus, "broken", func(context.Context, event.Event) error { return errors.New("no") })
	r.publish(t, newEvent())
	r.exec(t, `UPDATE outbox_deliveries SET attempts = 19`)
	r.drain(t)
	if n := r.count(t, `SELECT count(*) FROM outbox_deliveries WHERE status = 'dead' AND attempts = 20`); n != 1 {
		t.Fatal("want a dead delivery")
	}
}

func TestReplicasNeverShareADelivery(t *testing.T) {
	r := newRig(t)
	const events = 40
	var handled atomic.Int64
	event.SubscribeAll(r.bus, "a", func(context.Context, event.Event) error {
		handled.Add(1)
		time.Sleep(time.Millisecond)
		return nil
	})
	for range events {
		r.publish(t, newEvent())
	}
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			if _, err := r.disp.Drain(ctx); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if handled.Load() != events || r.count(t, `SELECT count(*) FROM outbox_deliveries WHERE status <> 'done'`) != 0 {
		t.Fatalf("handled %d times, want %d", handled.Load(), events)
	}
}

func TestRunDeliversSoonAfterTheCommitAndStops(t *testing.T) {
	r := newRig(t)
	got := make(chan struct{}, 1)
	event.SubscribeAll(r.bus, "a", func(context.Context, event.Event) error { got <- struct{}{}; return nil })
	rctx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); r.disp.Run(rctx) }()
	defer func() {
		stop()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("Run must return when its context ends")
		}
	}()
	time.Sleep(300 * time.Millisecond) // idle, waiting for a notification
	r.publish(t, newEvent())
	select {
	case <-got:
	case <-time.After(2 * time.Second): // less than the poll interval
		t.Fatal("a commit must wake the dispatcher")
	}
}

func TestPurgeKeepsUndelivered(t *testing.T) {
	r := newRig(t)
	fail := false
	event.SubscribeAll(r.bus, "a", func(context.Context, event.Event) error {
		if fail {
			return errors.New("no")
		}
		return nil
	})
	r.publish(t, newEvent())
	r.drain(t)
	fail = true
	r.publish(t, newEvent())
	r.drain(t)
	if err := r.disp.Purge(ctx, time.Now().Add(-time.Hour)); err != nil || r.count(t, `SELECT count(*) FROM outbox`) != 2 {
		t.Fatalf("recent events stay: %v", err)
	}
	if err := r.disp.Purge(ctx, time.Now().Add(time.Hour)); err != nil || r.count(t, `SELECT count(*) FROM outbox`) != 1 {
		t.Fatalf("only the delivered event goes: %v", err)
	}
}
