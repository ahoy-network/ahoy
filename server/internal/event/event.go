// Package event is how one domain reacts to another. The emitter publishes a
// fact in the same transaction as its write; the composition root subscribes
// other domains to it. Neither side imports the other, and a transaction never
// spans two domains. The Postgres outbox lives in event/eventpg.
package event

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Actor is who caused an event. Tenant is the actor's own, which may differ
// from the tenant that owns the data. Workspace is set when an agent acted
// for User. The zero Actor is the system.
type Actor struct {
	Tenant    identity.TenantID
	User      identity.UserID
	Workspace identity.WorkspaceID
}

// Subject is what an event is about, e.g. {"workspace", "<uuid>"}.
type Subject struct {
	Kind string
	ID   string
}

// Event is something that happened in a domain. Type is "<domain>.<past
// tense>". Summary is one human sentence kept forever in the audit log: no
// emails or other personal data in it.
type Event struct {
	ID         identity.EventID
	Tenant     identity.TenantID // owner of the data
	Actor      Actor
	Type       string
	Version    int
	Subject    Subject
	Summary    string
	Payload    json.RawMessage
	OccurredAt time.Time
}

// New builds an event with a JSON payload. Payloads are plain structs of IDs
// and primitives, so one that cannot be encoded is a programming error: New
// panics.
func New(typ string, version int, tenant identity.TenantID, actor Actor, subject Subject, summary string, at time.Time, payload any) Event {
	raw, err := json.Marshal(payload)
	if err != nil {
		panic(fmt.Sprintf("event %s: encode payload: %v", typ, err))
	}
	return Event{
		ID: identity.NewEventID(), Tenant: tenant, Actor: actor, Type: typ, Version: version,
		Subject: subject, Summary: summary, Payload: raw, OccurredAt: at,
	}
}

// Publisher records events. Publish must be called inside the txn.Runner.Do of
// the write it describes, so both commit or neither does.
type Publisher interface {
	Publish(ctx context.Context, events ...Event) error
}

// Handler reacts to an event. Its writes commit together with the delivery
// mark, but it must still be idempotent: a delivery may be retried.
type Handler func(ctx context.Context, e Event) error

// Subscription is a named reaction. Type "" receives every event.
type Subscription struct {
	Name    string // "<consumer>.<reaction>"; stored, so renaming it orphans pending deliveries
	Type    string
	Version int
	Handle  Handler
}

func (s Subscription) matches(e Event) bool {
	return s.Type == "" || (s.Type == e.Type && s.Version == e.Version)
}

// Bus holds the subscriptions, all added at startup by the composition root.
type Bus struct{ subs []Subscription }

func (b *Bus) add(s Subscription) {
	if s.Name == "" {
		panic("event: a subscription needs a name")
	}
	for _, have := range b.subs {
		if have.Name == s.Name {
			panic("event: duplicate subscription " + s.Name)
		}
	}
	b.subs = append(b.subs, s)
}

// Subscriptions returns every subscription.
func (b *Bus) Subscriptions() []Subscription { return b.subs }

// Matching returns the subscriptions that receive e.
func (b *Bus) Matching(e Event) []Subscription {
	var out []Subscription
	for _, s := range b.subs {
		if s.matches(e) {
			out = append(out, s)
		}
	}
	return out
}

// Subscribe registers fn for one event type and version, decoding its payload.
func Subscribe[P any](b *Bus, typ string, version int, name string, fn func(ctx context.Context, e Event, payload P) error) {
	b.add(Subscription{Name: name, Type: typ, Version: version, Handle: func(ctx context.Context, e Event) error {
		var p P
		if err := json.Unmarshal(e.Payload, &p); err != nil {
			return errx.Wrap(err, "decode "+typ+" payload", errx.TypeInternal)
		}
		return fn(ctx, e, p)
	}})
}

// SubscribeAll registers fn for every event.
func SubscribeAll(b *Bus, name string, fn Handler) { b.add(Subscription{Name: name, Handle: fn}) }
