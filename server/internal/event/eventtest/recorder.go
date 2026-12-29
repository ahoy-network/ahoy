// Package eventtest has an in-memory event.Publisher for unit tests.
package eventtest

import (
	"context"
	"sync"

	"github.com/ahoy-network/ahoy/server/internal/event"
)

// Recorder remembers what was published. Err, when set, is returned instead.
type Recorder struct {
	mu     sync.Mutex
	events []event.Event
	Err    error
}

var _ event.Publisher = (*Recorder)(nil)

// Publish implements event.Publisher.
func (r *Recorder) Publish(_ context.Context, events ...event.Event) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Err != nil {
		return r.Err
	}
	r.events = append(r.events, events...)
	return nil
}

// Events returns a copy of what was published, in order.
func (r *Recorder) Events() []event.Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]event.Event(nil), r.events...)
}

// Types returns the published event types, in order.
func (r *Recorder) Types() []string {
	out := []string{}
	for _, e := range r.Events() {
		out = append(out, e.Type)
	}
	return out
}

// Reset forgets what was published.
func (r *Recorder) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = nil
}
