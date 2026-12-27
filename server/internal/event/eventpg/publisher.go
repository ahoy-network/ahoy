// Package eventpg is the transactional outbox: Publisher stores events with
// one delivery per subscriber, in the caller's transaction, and Dispatcher
// runs the subscribers after the commit.
package eventpg

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event"
)

const channel = "ahoy_events"

// Publisher implements event.Publisher.
type Publisher struct{ bus *event.Bus }

var _ event.Publisher = (*Publisher)(nil)

// NewPublisher returns a Publisher for the subscribers of bus.
func NewPublisher(bus *event.Bus) *Publisher { return &Publisher{bus: bus} }

// Publish stores the events. Outside a transaction it fails: the event could
// then exist without its write, or the other way round.
func (p *Publisher) Publish(ctx context.Context, events ...event.Event) error {
	tx, ok := database.Tx(ctx)
	if !ok {
		return errx.Internal("event published outside a transaction")
	}
	for _, e := range events {
		if _, err := tx.Exec(ctx, `INSERT INTO outbox
			(id, tenant_id, actor_tenant_id, actor_user_id, actor_workspace_id, type, version, subject_kind, subject_id, summary, payload, occurred_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
			e.ID, e.Tenant, e.Actor.Tenant, e.Actor.User, e.Actor.Workspace, e.Type, e.Version,
			e.Subject.Kind, e.Subject.ID, e.Summary, []byte(e.Payload), e.OccurredAt); err != nil {
			return errx.Wrap(err, "store event "+e.Type, errx.TypeInternal)
		}
		for _, s := range p.bus.Matching(e) {
			if _, err := tx.Exec(ctx, `INSERT INTO outbox_deliveries (event_id, tenant_id, subscriber) VALUES ($1,$2,$3)`,
				e.ID, e.Tenant, s.Name); err != nil {
				return errx.Wrap(err, "store delivery to "+s.Name, errx.TypeInternal)
			}
		}
	}
	_, err := tx.Exec(ctx, `SELECT pg_notify($1, '')`, channel) // sent on commit
	return errx.Wrap(err, "notify events", errx.TypeInternal)
}
