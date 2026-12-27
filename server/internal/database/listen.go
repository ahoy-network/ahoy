package database

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	listenRetry = time.Second
	listenCheck = 15 * time.Second // finds a connection that died without a word
	pingTimeout = 5 * time.Second
)

// Listen passes the notifications of a channel to receive until ctx is done,
// reconnecting as needed. It calls started each time it begins to listen: what
// was notified before then is lost. The channel must be a constant.
func Listen(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger, channel string, started func(), receive func(payload string)) {
	for ctx.Err() == nil {
		if err := listen(ctx, pool, channel, started, receive); err != nil && ctx.Err() == nil {
			log.Warn("listening interrupted; reconnecting", "channel", channel, "err", err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(listenRetry):
		}
	}
}

// listen returns when its connection breaks.
func listen(ctx context.Context, pool *pgxpool.Pool, channel string, started func(), receive func(string)) error {
	pooled, err := pool.Acquire(ctx)
	if err != nil {
		return err
	}
	// Out of the pool: nobody else may get a connection that listens.
	conn := pooled.Hijack()
	defer func() {
		cctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = conn.Close(cctx)
	}()
	if _, err := conn.Exec(ctx, "LISTEN "+pgx.Identifier{channel}.Sanitize()); err != nil {
		return err
	}
	started()
	for {
		payload, err := nextNotification(ctx, conn)
		if err != nil {
			return err
		}
		receive(payload)
	}
}

// nextNotification checks the connection while it waits.
func nextNotification(ctx context.Context, conn *pgx.Conn) (string, error) {
	for {
		wctx, cancel := context.WithTimeout(ctx, listenCheck)
		n, err := conn.WaitForNotification(wctx)
		waited := wctx.Err() != nil
		cancel()
		if err == nil {
			return n.Payload, nil
		}
		if !waited || ctx.Err() != nil || conn.IsClosed() {
			return "", err
		}
		pctx, cancel := context.WithTimeout(ctx, pingTimeout)
		err = conn.Ping(pctx)
		cancel()
		if err != nil {
			return "", err
		}
	}
}
