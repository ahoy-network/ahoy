// Package livepg carries live notices between replicas with Postgres
// LISTEN/NOTIFY.
package livepg

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/live"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	channel        = "ahoy_live"
	deliverTimeout = 5 * time.Second
)

// Announcer implements live.Announcer.
type Announcer struct{ pool *pgxpool.Pool }

var _ live.Announcer = (*Announcer)(nil)

// NewAnnouncer returns an Announcer over pool.
func NewAnnouncer(pool *pgxpool.Pool) *Announcer { return &Announcer{pool: pool} }

// Announce implements live.Announcer.
func (a *Announcer) Announce(ctx context.Context, n live.Notice) error {
	raw, err := json.Marshal(n)
	if err != nil {
		return errx.Wrap(err, "encode notice", errx.TypeInternal)
	}
	_, err = database.Q(ctx, a.pool).Exec(ctx, `SELECT pg_notify($1, $2)`, channel, string(raw))
	return errx.Wrap(err, "announce", errx.TypeInternal)
}

// Listen passes to a receiver what any replica announces, until ctx is done.
func Listen(ctx context.Context, pool *pgxpool.Pool, to live.Receiver, log *slog.Logger) {
	database.Listen(ctx, pool, log, channel, to.Resync, func(raw string) {
		var n live.Notice
		if err := json.Unmarshal([]byte(raw), &n); err != nil {
			log.Error("unreadable live notice", "err", err)
			to.Resync()
			return
		}
		ctx, cancel := context.WithTimeout(ctx, deliverTimeout)
		defer cancel()
		to.Deliver(ctx, n)
	})
}
