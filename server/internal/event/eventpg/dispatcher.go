package eventpg

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	maxAttempts    = 20 // about nine hours of retries, then 'dead'
	maxBackoff     = time.Hour
	batch          = 100 // per subscriber and round, so none starves the others
	handlerTimeout = 30 * time.Second
	pollInterval   = 5 * time.Second // finds retries that are due and missed notifications
	purgeInterval  = time.Hour
	retention      = 7 * 24 * time.Hour // delivered events; the audit log keeps the history
)

// Dispatcher delivers stored events to their subscribers. Several replicas may
// run at once: each delivery is claimed with a row lock.
type Dispatcher struct {
	pool *pgxpool.Pool
	tx   database.Runner
	bus  *event.Bus
	log  *slog.Logger
}

// NewDispatcher returns a Dispatcher.
func NewDispatcher(pool *pgxpool.Pool, bus *event.Bus, log *slog.Logger) *Dispatcher {
	return &Dispatcher{pool: pool, tx: database.NewRunner(pool), bus: bus, log: log}
}

// Run delivers events until ctx is done.
func (d *Dispatcher) Run(ctx context.Context) {
	var conn *pgxpool.Conn
	defer func() {
		if conn != nil {
			d.unlisten(conn)
		}
	}()
	var purged time.Time
	for ctx.Err() == nil {
		// Listen before draining: an event committed in between still wakes us.
		if conn == nil {
			conn = d.listen(ctx)
		}
		if _, err := d.Drain(ctx); err != nil && ctx.Err() == nil {
			d.log.Error("event dispatch failed", "err", err)
		}
		if time.Since(purged) > purgeInterval {
			purged = time.Now()
			if err := d.Purge(ctx, time.Now().Add(-retention)); err != nil && ctx.Err() == nil {
				d.log.Error("event purge failed", "err", err)
			}
		}
		conn = d.wait(ctx, conn)
	}
}

func (d *Dispatcher) listen(ctx context.Context) *pgxpool.Conn {
	conn, err := d.pool.Acquire(ctx)
	if err == nil {
		if _, err = conn.Exec(ctx, "LISTEN "+channel); err == nil {
			return conn
		}
		conn.Release()
	}
	if ctx.Err() == nil {
		d.log.Warn("cannot listen for events; polling", "err", err)
	}
	return nil
}

// unlisten closes the connection instead of returning it to the pool, where it
// would keep receiving notifications nobody reads.
func (d *Dispatcher) unlisten(conn *pgxpool.Conn) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = conn.Hijack().Close(ctx)
}

// wait blocks until a notification, the poll interval or ctx. It returns the
// connection to keep using, or nil when it broke.
func (d *Dispatcher) wait(ctx context.Context, conn *pgxpool.Conn) *pgxpool.Conn {
	wctx, cancel := context.WithTimeout(ctx, pollInterval)
	defer cancel()
	if conn == nil {
		<-wctx.Done()
		return nil
	}
	_, err := conn.Conn().WaitForNotification(wctx)
	if err != nil && (wctx.Err() == nil || conn.Conn().IsClosed()) {
		d.unlisten(conn)
		return nil
	}
	return conn
}

// Drain delivers everything that is due and returns how many deliveries
// succeeded. A failing handler is retried later and is not an error here.
func (d *Dispatcher) Drain(ctx context.Context) (int, error) {
	total := 0
	for {
		claimed := 0
		for _, s := range d.bus.Subscriptions() {
			for range batch {
				found, ok, err := d.deliverNext(ctx, s)
				if err != nil {
					return total, err
				}
				if !found {
					break
				}
				claimed++
				if ok {
					total++
				}
			}
		}
		if claimed == 0 {
			return total, nil
		}
	}
}

// deliverNext runs one due delivery of s. The handler's writes and the 'done'
// mark share a transaction.
func (d *Dispatcher) deliverNext(ctx context.Context, s event.Subscription) (found, ok bool, err error) {
	var e event.Event
	err = d.tx.Do(ctx, func(ctx context.Context) error {
		tx, _ := database.Tx(ctx)
		var payload []byte
		err := tx.QueryRow(ctx, `SELECT o.id, o.tenant_id, o.actor_tenant_id, o.actor_user_id, o.actor_workspace_id,
				o.type, o.version, o.subject_kind, o.subject_id, o.summary, o.payload, o.occurred_at
			FROM outbox_deliveries d JOIN outbox o ON o.id = d.event_id
			WHERE d.subscriber = $1 AND d.status = 'pending' AND d.next_at <= now()
			ORDER BY o.seq LIMIT 1 FOR UPDATE OF d SKIP LOCKED`, s.Name).
			Scan(&e.ID, &e.Tenant, &e.Actor.Tenant, &e.Actor.User, &e.Actor.Workspace,
				&e.Type, &e.Version, &e.Subject.Kind, &e.Subject.ID, &e.Summary, &payload, &e.OccurredAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return errx.Wrap(err, "claim delivery", errx.TypeInternal)
		}
		found, e.Payload = true, payload
		if err := handle(ctx, s, e); err != nil {
			return err // roll back the handler's writes
		}
		_, err = tx.Exec(ctx, `UPDATE outbox_deliveries SET status = 'done', attempts = attempts + 1, last_error = ''
			WHERE event_id = $1 AND subscriber = $2`, e.ID, s.Name)
		return errx.Wrap(err, "mark delivery done", errx.TypeInternal)
	})
	switch {
	case err == nil:
		return found, found, nil
	case !found || ctx.Err() != nil:
		return found, false, err // database trouble or shutdown, not the handler's fault
	default: // the handler failed, or its transaction could not commit
		return true, false, d.fail(ctx, s, e, err)
	}
}

func handle(ctx context.Context, s event.Subscription, e event.Event) (err error) {
	ctx, cancel := context.WithTimeout(ctx, handlerTimeout)
	defer cancel()
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return s.Handle(ctx, e)
}

// fail schedules a retry with exponential backoff, or gives up.
func (d *Dispatcher) fail(ctx context.Context, s event.Subscription, e event.Event, cause error) error {
	var status string
	var attempts int
	err := d.pool.QueryRow(ctx, `UPDATE outbox_deliveries SET
			attempts = attempts + 1,
			status = CASE WHEN attempts + 1 >= $3 THEN 'dead' ELSE status END,
			next_at = now() + least(power(2, attempts + 1), $4) * interval '1 second',
			last_error = left($5, 1000)
		WHERE event_id = $1 AND subscriber = $2 AND status = 'pending' RETURNING status, attempts`,
		e.ID, s.Name, maxAttempts, maxBackoff.Seconds(), cause.Error()).Scan(&status, &attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // another replica delivered it meanwhile
	}
	if err != nil {
		return errx.Wrap(err, "record failed delivery", errx.TypeInternal)
	}
	level, msg := slog.LevelWarn, "event delivery failed; will retry"
	if status == "dead" {
		level, msg = slog.LevelError, "event delivery given up"
	}
	d.log.Log(ctx, level, msg, "subscriber", s.Name, "event", e.ID.String(), "type", e.Type, "attempts", attempts, "err", cause)
	return nil
}

// Purge deletes events older than before that every subscriber received.
func (d *Dispatcher) Purge(ctx context.Context, before time.Time) error {
	_, err := d.pool.Exec(ctx, `DELETE FROM outbox o WHERE o.occurred_at < $1
		AND NOT EXISTS (SELECT 1 FROM outbox_deliveries d WHERE d.event_id = o.id AND d.status <> 'done')`, before)
	return errx.Wrap(err, "purge events", errx.TypeInternal)
}
