// Package noticesvc implements notice.Commands and notice.Queries.
package noticesvc

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/txn"
)

// Deps are what the service needs. Places says whether who let a system in may
// still write.
type Deps struct {
	Repository notice.Repository
	Rooms      room.Queries
	Messages   message.Commands
	Places     team.Places
	Tx         txn.Runner
	Events     event.Publisher
}

// Service orchestrates the use cases of notices.
type Service struct {
	repo     notice.Repository
	rooms    room.Queries
	messages message.Commands
	places   team.Places
	tx       txn.Runner
	events   event.Publisher
	now      func() time.Time
}

var (
	_ notice.Commands = (*Service)(nil)
	_ notice.Queries  = (*Service)(nil)
)

// New builds the service.
func New(d Deps) *Service {
	return &Service{
		repo: d.Repository, rooms: d.Rooms, messages: d.Messages, places: d.Places, tx: d.Tx, events: d.Events,
		now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
	}
}

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

func (s *Service) manages(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID) error {
	access, err := s.rooms.Access(ctx, tenant, room.Participant{User: user}, in)
	if err != nil {
		return err
	}
	if !access.Can(room.ActionManage) {
		return errx.Forbidden("only who manages the channel decides which systems send notices to it")
	}
	return nil
}

// Create lets a system send notices to a room.
func (s *Service) Create(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, input notice.Create) (notice.Issued, error) {
	if err := input.Validate(); err != nil {
		return notice.Issued{}, err
	}
	if err := s.manages(ctx, tenant, user, in); err != nil {
		return notice.Issued{}, err
	}
	secret, err := notice.NewSecret(tenant)
	if err != nil {
		return notice.Issued{}, err
	}
	source := notice.Source{
		ID: identity.NewNoticeSourceID(), Tenant: tenant, Room: in, Name: strings.TrimSpace(input.Name),
		Hint: notice.HintOf(secret), Hash: notice.HashOf(secret), CreatedBy: user, CreatedAt: s.now(),
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Create(ctx, source); err != nil {
			return err
		}
		return s.events.Publish(ctx, notice.NewSourceCreated(source))
	})
	if err != nil {
		return notice.Issued{}, err
	}
	return notice.Issued{Source: source, Secret: secret}, nil
}

// Remove closes the address of a source.
func (s *Service) Remove(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, id identity.NoticeSourceID) error {
	if err := s.manages(ctx, tenant, user, in); err != nil {
		return err
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		source, err := s.repo.Lock(ctx, tenant, in, id)
		if err != nil {
			return err
		}
		if err := s.repo.Delete(ctx, tenant, id); err != nil {
			return err
		}
		return s.events.Publish(ctx, notice.NewSourceRemoved(source, user, s.now()))
	})
}

// Receive posts a notice.
func (s *Service) Receive(ctx context.Context, secret string, input notice.Send) error {
	tenant, hash, err := notice.ParseSecret(secret)
	if err != nil {
		return err
	}
	source, err := s.repo.FindByHash(ctx, tenant, hash)
	if isType(err, errx.TypeNotFound) {
		return notice.ErrUnknown()
	}
	if err != nil {
		return err
	}
	used, err := s.repo.Use(ctx, tenant, source.ID, s.now())
	if err != nil {
		return err
	}
	if used > notice.PerMinute {
		return notice.ErrTooMany()
	}
	if err := input.Validate(); err != nil {
		return err
	}
	standing, err := s.places.Recent(ctx, tenant, source.CreatedBy)
	if err != nil {
		return err
	}
	if !standing.Has(permission.MessageSend) {
		return silent()
	}
	_, err = s.messages.Post(ctx, tenant, room.Participant{User: source.CreatedBy}, source.Room, message.Post{
		Body: input.Text(), Source: source.Name, ClientKey: notice.ClientKeyFor(source.ID, input.Key),
	})
	if isType(err, errx.TypeNotFound) || isType(err, errx.TypeAuthorization) {
		return silent()
	}
	return err
}

func silent() error {
	return errx.Forbidden("whoever set up these notices can no longer write in the channel; someone there has to set them up again")
}

func isType(err error, typ errx.Type) bool {
	var ex *errx.Error
	return errx.As(err, &ex) && ex.Type == typ
}

// List returns who sends notices to a room.
func (s *Service) List(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, page query.Pagination) (query.Paginated[notice.View], error) {
	out := query.Paginated[notice.View]{Items: []notice.View{}}
	if err := s.manages(ctx, tenant, user, in); err != nil {
		return out, err
	}
	found, err := s.repo.List(ctx, tenant, in, page)
	if err != nil {
		return out, err
	}
	out.Page = found.Page
	users, who := make([]identity.UserID, len(found.Items)), make([]room.Participant, len(found.Items))
	for i, x := range found.Items {
		users[i], who[i] = x.CreatedBy, room.Participant{User: x.CreatedBy}
	}
	here, err := s.rooms.PeopleIn(ctx, tenant, in, users)
	if err != nil {
		return out, err
	}
	names, err := s.rooms.Names(ctx, tenant, who)
	if err != nil {
		return out, err
	}
	for i, x := range found.Items {
		out.Items = append(out.Items, notice.View{Source: x, By: names[who[i]], Silent: !slices.Contains(here, x.CreatedBy)})
	}
	return out, nil
}
