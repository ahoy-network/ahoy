package event_test

import (
	"context"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

type payload struct {
	N int `json:"n"`
}

func newEvent(typ string, version int, body any) event.Event {
	return event.New(typ, version, identity.NewTenantID(), event.Actor{}, event.Subject{Kind: "x", ID: "1"}, "Did", time.Now(), body)
}

func TestBusMatchesTypeAndVersionAndDecodes(t *testing.T) {
	bus := &event.Bus{}
	var got int
	event.Subscribe(bus, "x.done", 1, "y.react", func(_ context.Context, _ event.Event, p payload) error { got = p.N; return nil })
	event.SubscribeAll(bus, "log.all", func(context.Context, event.Event) error { return nil })

	for typ, want := range map[string]int{"x.done": 2, "x.other": 1} {
		if n := len(bus.Matching(newEvent(typ, 1, payload{}))); n != want {
			t.Errorf("%s: %d subscribers, want %d", typ, n, want)
		}
	}
	if n := len(bus.Matching(newEvent("x.done", 2, payload{}))); n != 1 {
		t.Errorf("another version reaches only the catch-all, got %d", n)
	}

	e := newEvent("x.done", 1, payload{N: 7})
	react := bus.Matching(e)[0]
	if err := react.Handle(context.Background(), e); err != nil || got != 7 {
		t.Fatalf("handled %d, %v", got, err)
	}
	e.Payload = []byte(`{"n":"not a number"}`)
	if react.Handle(context.Background(), e) == nil {
		t.Fatal("an undecodable payload must be an error")
	}
}

func TestDuplicateSubscriptionPanics(t *testing.T) {
	bus := &event.Bus{}
	noop := func(context.Context, event.Event) error { return nil }
	event.SubscribeAll(bus, "a", noop)
	defer func() {
		if recover() == nil {
			t.Fatal("two subscriptions with one name would share deliveries")
		}
	}()
	event.SubscribeAll(bus, "a", noop)
}
