// Package livesvc implements the live ports over the connections of this
// replica.
package livesvc

import (
	"context"
	"log/slog"
	"slices"
	"sync"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/live"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/team"
)

type connections map[identity.UserID]map[*subscription]struct{}

// Service keeps the open connections and decides who hears each notice.
type Service struct {
	announcer live.Announcer
	rooms     room.Queries
	guests    team.Guests
	people    person.Commands
	log       *slog.Logger

	mu      sync.Mutex
	open    map[identity.TenantID]connections
	done    chan struct{}
	stopped bool
}

var (
	_ live.Commands = (*Service)(nil)
	_ live.Queries  = (*Service)(nil)
	_ live.Receiver = (*Service)(nil)
	_ live.Presence = (*Service)(nil)
)

// New builds the service.
func New(announcer live.Announcer, rooms room.Queries, guests team.Guests, people person.Commands, log *slog.Logger) *Service {
	return &Service{announcer: announcer, rooms: rooms, guests: guests, people: people, log: log, open: map[identity.TenantID]connections{}, done: make(chan struct{})}
}

// Announce sends a notice to every replica.
func (s *Service) Announce(ctx context.Context, n live.Notice) error {
	return s.announcer.Announce(ctx, n)
}

// Here implements live.Presence. The page of a person is open; the programs of
// their agents also listen, and do not say this.
func (s *Service) Here(ctx context.Context, tenant identity.TenantID, user identity.UserID) error {
	arrived, err := s.people.Here(ctx, tenant, user)
	if err != nil || !arrived {
		return err
	}
	return s.announcer.Announce(ctx, live.Notice{Tenant: tenant, Topic: live.TopicPresence})
}

// Subscribe opens a connection.
func (s *Service) Subscribe(user identity.UserID, tenants ...identity.TenantID) live.Subscription {
	sub := &subscription{ready: make(chan struct{}, 1), done: s.done}
	sub.close = func() { s.remove(user, tenants, sub) }
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, tenant := range tenants {
		if s.open[tenant] == nil {
			s.open[tenant] = connections{}
		}
		if s.open[tenant][user] == nil {
			s.open[tenant][user] = map[*subscription]struct{}{}
		}
		s.open[tenant][user][sub] = struct{}{}
	}
	sub.add(func(p *live.Signals) { p.Sync = true })
	return sub
}

func (s *Service) remove(user identity.UserID, tenants []identity.TenantID, sub *subscription) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, tenant := range tenants {
		delete(s.open[tenant][user], sub)
		if len(s.open[tenant][user]) == 0 {
			delete(s.open[tenant], user)
		}
		if len(s.open[tenant]) == 0 {
			delete(s.open, tenant)
		}
	}
}

// Stop ends every connection, present and future.
func (s *Service) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.stopped {
		s.stopped = true
		close(s.done)
	}
}

func (s *Service) connected(tenant identity.TenantID) []identity.UserID {
	s.mu.Lock()
	defer s.mu.Unlock()
	users := make([]identity.UserID, 0, len(s.open[tenant]))
	for u := range s.open[tenant] {
		users = append(users, u)
	}
	return users
}

func (s *Service) tell(tenant identity.TenantID, users []identity.UserID, change func(*live.Signals)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, u := range users {
		for sub := range s.open[tenant][u] {
			sub.add(change)
		}
	}
}

// Deliver passes a notice to the connections it is for. One for the whole team
// does not reach its guests: it would tell them of what they do not see.
func (s *Service) Deliver(ctx context.Context, n live.Notice) {
	users := s.connected(n.Tenant)
	if len(users) == 0 {
		return
	}
	if !n.Room.IsZero() {
		inside, err := s.rooms.PeopleIn(ctx, n.Tenant, n.Room, users)
		if err != nil {
			s.log.Error("cannot tell who hears a notice; asking everyone to sync", "err", err)
			s.tell(n.Tenant, users, func(p *live.Signals) { p.Sync = true })
			return
		}
		users = append(inside, n.Users...)
	} else if len(n.Users) > 0 {
		users = n.Users
	} else {
		guests, err := s.guests.Guests(ctx, n.Tenant)
		if err != nil {
			s.log.Error("cannot tell who hears a notice; asking everyone to sync", "err", err)
			s.tell(n.Tenant, users, func(p *live.Signals) { p.Sync = true })
			return
		}
		users = slices.DeleteFunc(users, func(u identity.UserID) bool { return slices.Contains(guests, u) })
	}
	s.tell(n.Tenant, users, func(p *live.Signals) {
		switch n.Topic {
		case live.TopicMessages:
			if p.Messages == nil {
				p.Messages = map[identity.RoomID]int64{}
			}
			p.Messages[n.Room] = max(p.Messages[n.Room], n.Rev)
		case live.TopicRooms:
			p.Rooms = true
		case live.TopicInbox:
			p.Inbox = true
		case live.TopicContext:
			p.Context = true
		case live.TopicAgents:
			p.Agents = true
		case live.TopicActivity:
			p.Activity = true
		case live.TopicPeople:
			p.People = true
		case live.TopicPresence:
			p.Presence = true
		case live.TopicTeam:
			p.Team = true
		default: // from a newer replica during a deploy
			p.Sync = true
		}
	})
}

// Resync asks every connection to sync.
func (s *Service) Resync() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, users := range s.open {
		for _, subs := range users {
			for sub := range subs {
				sub.add(func(p *live.Signals) { p.Sync = true })
			}
		}
	}
}

type subscription struct {
	ready chan struct{}
	done  <-chan struct{}
	close func()

	mu      sync.Mutex
	pending live.Signals
}

func (s *subscription) add(change func(*live.Signals)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change(&s.pending)
	select {
	case s.ready <- struct{}{}:
	default: // already waiting to be taken
	}
}

// Ready implements live.Subscription.
func (s *subscription) Ready() <-chan struct{} { return s.ready }

// Done implements live.Subscription.
func (s *subscription) Done() <-chan struct{} { return s.done }

// Close implements live.Subscription.
func (s *subscription) Close() { s.close() }

// Take implements live.Subscription.
func (s *subscription) Take() live.Signals {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.pending
	s.pending = live.Signals{}
	return out
}
