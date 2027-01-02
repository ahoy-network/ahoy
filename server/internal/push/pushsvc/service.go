// Package pushsvc implements push.Commands and push.Queries.
package pushsvc

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/botturn"
	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/draft"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/inbox"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/push"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/txn"
)

const (
	batch   = 20          // sent at the same time
	attempt = time.Minute // to send one, before another replica tries
)

// Deps are what the service needs.
type Deps struct {
	Repository push.Repository
	Finder     push.Finder
	Sender     push.Sender
	Rooms      room.Queries
	Messages   message.Queries
	Drafts     draft.Queries
	Inboxes    inbox.Queries
	Contexts   contextdoc.Queries
	Calls      notice.Queries
	Tools      bottool.Queries
	Turns      botturn.Queries
	Places     team.Places
	Pending    push.Pending
	Tx         txn.Runner
	Events     event.Publisher
	PublicURL  string
	Log        *slog.Logger
}

// Service implements push.Commands and push.Queries.
type Service struct {
	Deps
	now func() time.Time
}

var (
	_ push.Commands = (*Service)(nil)
	_ push.Queries  = (*Service)(nil)
)

// New returns a Service.
func New(d Deps) *Service { return &Service{Deps: d, now: time.Now} }

// WithClock replaces the clock, for tests.
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

func (s *Service) devices(ctx context.Context, user identity.UserID) ([]push.Device, error) {
	return s.Finder.Devices(ctx, user, s.now().UTC().Add(-push.Idle))
}

// Overview implements push.Queries.
func (s *Service) Overview(ctx context.Context, tenant identity.TenantID, user identity.UserID) (push.Overview, error) {
	devices, err := s.devices(ctx, user)
	if err != nil {
		return push.Overview{}, err
	}
	p, err := s.Repository.Preferences(ctx, tenant, user)
	return push.Overview{PublicKey: s.Sender.PublicKey(), Preferences: p, Devices: devices}, err
}

// Register implements push.Commands.
func (s *Service) Register(ctx context.Context, tenant identity.TenantID, user identity.UserID, session identity.SessionID, input push.Register) (push.Device, error) {
	if err := input.Validate(); err != nil {
		return push.Device{}, err
	}
	now := s.now().UTC()
	out := push.Device{
		ID: identity.NewPushDeviceID(), Tenant: tenant, User: user, Session: session,
		Name: strings.TrimSpace(input.Name), Address: input.Address, CreatedAt: now, SeenAt: now,
	}
	err := s.Tx.Do(ctx, func(ctx context.Context) error {
		if err := s.Repository.AddDevice(ctx, out); err != nil {
			return err
		}
		if err := s.Events.Publish(ctx, push.NewDeviceAdded(out)); err != nil {
			return err
		}
		all, err := s.devices(ctx, user)
		if err != nil {
			return err
		}
		for _, old := range all[min(push.MaxDevices, len(all)):] {
			if err := s.remove(ctx, old); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

// Renew implements push.Commands.
func (s *Service) Renew(ctx context.Context, _ identity.TenantID, user identity.UserID, session identity.SessionID, id identity.PushDeviceID, input push.Register) (push.Device, error) {
	if err := input.Validate(); err != nil {
		return push.Device{}, err
	}
	d, err := s.device(ctx, user, id)
	if err != nil {
		return push.Device{}, err
	}
	d.Session, d.Name, d.Address, d.SeenAt = session, strings.TrimSpace(input.Name), input.Address, s.now().UTC()
	there, err := s.Repository.RenewDevice(ctx, d)
	if err == nil && !there {
		err = errNoDevice()
	}
	return d, err
}

func errNoDevice() error { return errx.NotFound("device not found") }

func (s *Service) remove(ctx context.Context, d push.Device) error {
	return s.Tx.Do(ctx, func(ctx context.Context) error {
		if there, err := s.Repository.DeleteDevice(ctx, d); err != nil || !there {
			return err
		}
		return s.Events.Publish(ctx, push.NewDeviceRemoved(d, s.now().UTC()))
	})
}

// device finds one of the person, also when Ahoy was not opened there for long.
func (s *Service) device(ctx context.Context, user identity.UserID, id identity.PushDeviceID) (push.Device, error) {
	all, err := s.Finder.Devices(ctx, user, time.Time{})
	if err != nil {
		return push.Device{}, err
	}
	for _, d := range all {
		if d.ID == id {
			return d, nil
		}
	}
	return push.Device{}, errNoDevice()
}

// Remove implements push.Commands.
func (s *Service) Remove(ctx context.Context, _ identity.TenantID, user identity.UserID, id identity.PushDeviceID) error {
	d, err := s.device(ctx, user, id)
	if err != nil {
		return err
	}
	return s.remove(ctx, d)
}

// EndSession implements push.Commands.
func (s *Service) EndSession(ctx context.Context, user identity.UserID, session identity.SessionID) error {
	if session.IsZero() {
		return nil
	}
	all, err := s.Finder.Devices(ctx, user, time.Time{})
	if err != nil {
		return err
	}
	for _, d := range all {
		if d.Session == session {
			if err := s.remove(ctx, d); err != nil {
				return err
			}
		}
	}
	return nil
}

// SetPreferences implements push.Commands.
func (s *Service) SetPreferences(ctx context.Context, tenant identity.TenantID, user identity.UserID, p push.Preferences) error {
	return s.Repository.SetPreferences(ctx, tenant, user, p)
}

// Test implements push.Commands.
func (s *Service) Test(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.PushDeviceID) error {
	d, err := s.device(ctx, user, id)
	if err != nil {
		return err
	}
	if d.Address == (push.Address{}) {
		return errx.Business("open Ahoy on that device first")
	}
	place, in, err := s.place(ctx, tenant, user)
	if err != nil {
		return err
	}
	if !in {
		return team.ErrNoTeam()
	}
	return s.send(ctx, d, push.Text{Title: "Notifications work", Body: "This is how Ahoy tells you.", URL: s.address(place, "/me"), Tag: "test", Pending: s.pending(ctx, user)})
}

// pending is a number beside a notice, which goes also without it.
func (s *Service) pending(ctx context.Context, user identity.UserID) int {
	n, err := s.Pending.Pending(ctx, user)
	if err != nil {
		s.Log.WarnContext(ctx, "count what waits for a person", "error", err)
		return push.Unknown
	}
	return n
}

// send forgets a device that no longer wants notices.
func (s *Service) send(ctx context.Context, d push.Device, text push.Text) error {
	err := s.Sender.Send(ctx, d.Address, text)
	if isNotFound(err) {
		return errors.Join(err, s.remove(ctx, d))
	}
	return err
}

// place returns the team of tenant when the person is in it.
func (s *Service) place(ctx context.Context, tenant identity.TenantID, user identity.UserID) (team.Team, bool, error) {
	mine, err := s.Places.Mine(ctx, user)
	if err != nil {
		return team.Team{}, false, err
	}
	for _, t := range mine {
		if t.Tenant == tenant {
			return t, true, nil
		}
	}
	return team.Team{}, false, nil
}

func (s *Service) address(t team.Team, path string) string {
	return s.PublicURL + "/s/" + t.Slug + path
}

// SendDue implements push.Commands.
func (s *Service) SendDue(ctx context.Context) (int, error) {
	sent := 0
	var failed []error
	for ctx.Err() == nil {
		now := s.now().UTC()
		taken, err := s.Finder.Take(ctx, now, now.Add(attempt), batch)
		if err != nil {
			return sent, errors.Join(append(failed, err)...)
		}
		var mu sync.Mutex
		var all sync.WaitGroup
		for _, t := range taken {
			all.Go(func() {
				done, err := s.deliver(ctx, t)
				mu.Lock()
				defer mu.Unlock()
				if done {
					sent++
				}
				if err != nil {
					failed = append(failed, err)
				}
			})
		}
		all.Wait()
		if len(taken) < batch {
			break
		}
	}
	return sent, errors.Join(failed...)
}

// deliver sends one notice if it still matters, and reports whether it did.
func (s *Service) deliver(ctx context.Context, t push.Taken) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, attempt/2)
	defer cancel()
	text, matters, err := s.write(ctx, t.Notice)
	if isNotFound(err) { // it went while this looked
		matters, err = false, nil
	}
	if err == nil && (!matters || t.Device.Address == (push.Address{})) {
		return false, s.Repository.DeleteNotice(ctx, t.Notice)
	}
	if err == nil {
		err = s.send(ctx, t.Device, text)
		if err == nil {
			return true, s.Repository.DeleteNotice(ctx, t.Notice)
		}
		if isNotFound(err) { // the notices of the device went with it
			return false, nil
		}
	}
	// The time to try may be over, and what is left is short.
	ctx = context.WithoutCancel(ctx)
	next, worth := t.Notice.Again(s.now().UTC())
	if !worth {
		return false, errors.Join(err, s.Repository.DeleteNotice(ctx, t.Notice))
	}
	t.Notice.DueAt = next
	return false, errors.Join(err, s.Repository.Postpone(ctx, t.Notice))
}

// Forget implements push.Commands.
func (s *Service) Forget(ctx context.Context) error {
	return s.Finder.DeleteIdle(ctx, s.now().UTC().Add(-push.Forgotten))
}

func isNotFound(err error) bool {
	var ex *errx.Error
	return errx.As(err, &ex) && ex.Type == errx.TypeNotFound
}
