// Package schedulesvc implements schedule.Commands and schedule.Queries.
package schedulesvc

import (
	"context"
	"errors"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/schedule"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/txn"
)

const (
	atOnce = 100 // looked for in one round
	// sendingFor is how long one replica has to send it before another tries.
	sendingFor  = time.Minute
	sendTimeout = 15 * time.Second
)

// Deps are what the service needs. Places says whether the author may still
// write.
type Deps struct {
	Repository schedule.Repository
	Finder     schedule.Finder
	Rooms      room.Queries
	Messages   message.Commands
	Places     team.Places
	Tx         txn.Runner
	Events     event.Publisher
}

// Service orchestrates the use cases of messages for later.
type Service struct {
	repo     schedule.Repository
	finder   schedule.Finder
	rooms    room.Queries
	messages message.Commands
	places   team.Places
	tx       txn.Runner
	events   event.Publisher
	now      func() time.Time
}

var (
	_ schedule.Commands = (*Service)(nil)
	_ schedule.Queries  = (*Service)(nil)
)

// New builds the service.
func New(d Deps) *Service {
	return &Service{
		repo: d.Repository, finder: d.Finder, rooms: d.Rooms, messages: d.Messages, places: d.Places, tx: d.Tx, events: d.Events,
		now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
	}
}

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

// Create leaves a message for later.
func (s *Service) Create(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, input schedule.Create) (schedule.Schedule, error) {
	if err := input.Validate(); err != nil {
		return schedule.Schedule{}, err
	}
	access, err := s.rooms.Access(ctx, tenant, room.Participant{User: user}, in)
	if err != nil {
		return schedule.Schedule{}, err
	}
	if !access.Can(room.ActionPost) {
		return schedule.Schedule{}, errx.Forbidden("your role in this conversation does not allow writing")
	}
	now := s.now()
	next, ok := input.When.Next(now)
	if !ok {
		return schedule.Schedule{}, errx.Validation("that time has passed").WithDetail("field", "day")
	}
	x := schedule.Schedule{
		ID: identity.NewScheduleID(), Tenant: tenant, Room: in, User: user, Body: message.Clean(input.Body),
		When: input.When, NextAt: next, CreatedAt: now,
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Create(ctx, x); err != nil {
			return err
		}
		return s.events.Publish(ctx, schedule.NewCreated(x))
	})
	return x, err
}

// Delete forgets a message left for later.
func (s *Service) Delete(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, id identity.ScheduleID) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		x, err := s.repo.Lock(ctx, tenant, id)
		if err != nil {
			return err
		}
		if x.User != user || x.Room != in {
			return errx.NotFound("scheduled message not found")
		}
		if err := s.repo.Delete(ctx, tenant, id); err != nil {
			return err
		}
		return s.events.Publish(ctx, schedule.NewDeleted(x, s.now()))
	})
}

// List returns what user left for later in a room they are in.
func (s *Service) List(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, page query.Pagination) (query.Paginated[schedule.Schedule], error) {
	if _, err := s.rooms.Access(ctx, tenant, room.Participant{User: user}, in); err != nil {
		return query.Paginated[schedule.Schedule]{}, err
	}
	return s.repo.List(ctx, tenant, in, user, page)
}

// SendDue sends what has reached its time.
func (s *Service) SendDue(ctx context.Context) (int, error) {
	due, err := s.finder.Due(ctx, s.now(), atOnce)
	if err != nil {
		return 0, err
	}
	sent, failed := 0, []error{}
	for _, d := range due {
		ok, err := s.send(ctx, d)
		if err != nil {
			failed = append(failed, err)
		}
		if ok {
			sent++
		}
	}
	return sent, errors.Join(failed...)
}

// send posts one. Posting belongs to another domain, so taking it, posting and
// writing down that it went are three steps; whatever cuts them, sending it
// again posts nothing twice.
func (s *Service) send(ctx context.Context, d schedule.Due) (bool, error) {
	var x schedule.Schedule
	mine := false
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		var err error
		if x, err = s.repo.Lock(ctx, d.Tenant, d.ID); err != nil {
			return gone(err)
		}
		now := s.now()
		if mine = x.Ready(now); !mine {
			return nil
		}
		until := now.Add(sendingFor)
		x.ClaimedUntil = &until
		return s.repo.Update(ctx, x)
	})
	if err != nil || !mine {
		return false, err
	}
	allowed, err := s.post(ctx, x)
	if err != nil {
		return false, err
	}
	return allowed, s.tx.Do(ctx, func(ctx context.Context) error {
		now, key := s.now(), x.ClientKey()
		if x, err = s.repo.Lock(ctx, d.Tenant, d.ID); err != nil {
			return gone(err) // deleted meanwhile
		}
		if x.ClientKey() != key {
			return nil // another replica did it
		}
		x.ClaimedUntil = nil
		if !allowed {
			x.StoppedAt = &now
			if err := s.repo.Update(ctx, x); err != nil {
				return err
			}
			return s.events.Publish(ctx, schedule.NewStopped(x, now))
		}
		// What was missed meanwhile is not sent again and again.
		next, more := x.When.Next(now)
		if !more {
			return s.repo.Delete(ctx, d.Tenant, d.ID)
		}
		x.NextAt = next
		return s.repo.Update(ctx, x)
	})
}

// post says whether the author could write it.
func (s *Service) post(ctx context.Context, x schedule.Schedule) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	standing, err := s.places.Recent(ctx, x.Tenant, x.User)
	if err != nil {
		return false, err
	}
	if !standing.Has(permission.MessageSend) {
		return false, nil
	}
	_, err = s.messages.Post(ctx, x.Tenant, room.Participant{User: x.User}, x.Room, message.Post{Body: x.Body, ClientKey: x.ClientKey(), Scheduled: true})
	var ex *errx.Error
	if errx.As(err, &ex) && (ex.Type == errx.TypeNotFound || ex.Type == errx.TypeAuthorization || ex.Type == errx.TypeValidation) {
		return false, nil
	}
	return err == nil, err
}

func gone(err error) error {
	var ex *errx.Error
	if errx.As(err, &ex) && ex.Type == errx.TypeNotFound {
		return nil
	}
	return err
}
