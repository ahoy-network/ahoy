package pushtest

import (
	"context"
	"sync"

	"github.com/ahoy-network/ahoy/server/internal/push"
)

// Sent is a notice that a Sender took.
type Sent struct {
	To   push.Address
	Text push.Text
}

// Sender remembers what it was given. Err, when set, is returned instead.
type Sender struct {
	mu   sync.Mutex
	sent []Sent
	Err  error
}

var _ push.Sender = (*Sender)(nil)

// Send implements push.Sender.
func (s *Sender) Send(_ context.Context, to push.Address, text push.Text) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return s.Err
	}
	s.sent = append(s.sent, Sent{to, text})
	return nil
}

// PublicKey implements push.Sender.
func (s *Sender) PublicKey() string { return "key" }

// Take returns what was sent since the last time.
func (s *Sender) Take() []Sent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.sent
	s.sent = nil
	return out
}
