// Package noticesvc implements notice.Commands and notice.Queries.
package noticesvc

import (
	"cmp"
	"context"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/file"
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
	Said       message.Queries
	Files      file.Commands
	Places     team.Places
	Tx         txn.Runner
	Events     event.Publisher
}

// Service orchestrates the use cases of notices.
type Service struct {
	repo     notice.Repository
	rooms    room.Queries
	messages message.Commands
	said     message.Queries
	files    file.Commands
	places   team.Places
	tx       txn.Runner
	events   event.Publisher
	now      func() time.Time
	// answerIn is how long an app has to answer a call, and callEvery how often
	// it is looked whether it did.
	answerIn, callEvery time.Duration
}

var (
	_ notice.Commands       = (*Service)(nil)
	_ notice.Administration = (*Service)(nil)
	_ notice.Connector      = (*Service)(nil)
	_ notice.AgentTools     = (*Service)(nil)
	_ notice.Queries        = (*Service)(nil)
)

// New builds the service.
func New(d Deps) *Service {
	return &Service{
		repo: d.Repository, rooms: d.Rooms, messages: d.Messages, said: d.Said, files: d.Files, places: d.Places, tx: d.Tx, events: d.Events,
		now:      func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
		answerIn: notice.AnswerIn, callEvery: 200 * time.Millisecond,
	}
}

// WithPatience changes how long the answer to a call is waited for (tests).
func (s *Service) WithPatience(answerIn, callEvery time.Duration) *Service {
	s.answerIn, s.callEvery = answerIn, callEvery
	return s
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
	kind := cmp.Or(input.Kind, notice.KindHook)
	secret, err := notice.NewSecret(kind, tenant)
	if err != nil {
		return notice.Issued{}, err
	}
	source := notice.Source{
		ID: identity.NewNoticeSourceID(), Tenant: tenant, Room: in, Kind: kind, Name: strings.TrimSpace(input.Name),
		Hint: notice.HintOf(secret), Hash: notice.HashOf(secret), CreatedBy: user, CreatedAt: s.now(),
	}
	if source, err = input.Reads(source); err != nil {
		return notice.Issued{}, err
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
	out := notice.Issued{Source: source, Secret: secret}
	if input.SignKey == "" {
		out.SignKey = source.SignKey
	}
	return out, nil
}

// Change changes how a source with a recipe is read.
func (s *Service) Change(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, id identity.NoticeSourceID, input notice.Change) error {
	if err := input.Validate(); err != nil {
		return err
	}
	if err := s.manages(ctx, tenant, user, in); err != nil {
		return err
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		source, err := s.repo.Lock(ctx, tenant, in, id)
		if err != nil {
			return err
		}
		if source, err = input.Apply(source); err != nil {
			return err
		}
		if err := s.repo.Update(ctx, source); err != nil {
			return err
		}
		return s.events.Publish(ctx, notice.NewSourceChanged(source, user, input.Fields(), s.now()))
	})
}

// Try reads a recipe and a delivery, and posts nothing.
func (s *Service) Try(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, input notice.Try) (notice.Tried, error) {
	if err := input.Validate(); err != nil {
		return notice.Tried{}, err
	}
	if err := s.manages(ctx, tenant, user, in); err != nil {
		return notice.Tried{}, err
	}
	return input.Run()
}

// Remove closes the address of a source, for who manages its room.
func (s *Service) Remove(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, id identity.NoticeSourceID) error {
	if err := s.manages(ctx, tenant, user, in); err != nil {
		return err
	}
	source, err := s.repo.Find(ctx, tenant, id)
	if err != nil {
		return err
	}
	if source.Room != in {
		return errx.NotFound("notices not found")
	}
	if source.Kind == notice.KindApp {
		return errx.Forbidden("only an administrator takes out one that talks with people, in the settings of the server")
	}
	return s.remove(ctx, tenant, user, in, id)
}

func (s *Service) remove(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, id identity.NoticeSourceID) error {
	if err := s.giveUp(ctx, tenant, id); err != nil {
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
	source, err := s.find(ctx, notice.KindHook, secret)
	if err != nil {
		return err
	}
	if !source.Recipe.None() {
		return s.read(ctx, source, input)
	}
	if err := input.Validate(); err != nil {
		return err
	}
	said, key := input.Said(), input.Key
	if key == "" {
		key = said.ID
	}
	return s.tell(ctx, source, said, key, input.Text())
}

// read takes what a service sent to a source with a recipe. A service may send
// much more than what was chosen, so only what is posted counts for the limit.
func (s *Service) read(ctx context.Context, source notice.Source, input notice.Send) error {
	recipe, err := source.Recipe.Recipe()
	if err != nil {
		return err
	}
	if !recipe.Signed(source.SignKey, input) {
		return notice.ErrNotSigned(*recipe.Signature)
	}
	if at := s.now(); source.SeenAt == nil || at.Sub(*source.SeenAt) > time.Minute {
		if err := s.repo.Seen(ctx, source.Tenant, source.ID, at); err != nil {
			return err
		}
	}
	told, is, err := recipe.Read(input, source.Events)
	if err != nil || !is {
		return err
	}
	return s.tell(ctx, source, told.Said, told.Said.ID, told.Text)
}

// tell posts a notice.
func (s *Service) tell(ctx context.Context, source notice.Source, said notice.Said, key, text string) error {
	used, err := s.repo.Use(ctx, source.Tenant, source.ID, s.now())
	if err != nil {
		return err
	}
	if used > notice.PerMinute {
		return notice.ErrTooMany(notice.PerMinute)
	}
	standing, err := s.places.Recent(ctx, source.Tenant, source.CreatedBy)
	if err != nil {
		return err
	}
	if !standing.Has(permission.MessageSend) {
		return silent()
	}
	_, err = s.post(ctx, source, said, message.Post{Body: text, Source: source.Name, ClientKey: notice.ClientKeyFor(source.ID, key)})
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
	out.Items, err = s.views(ctx, tenant, found.Items)
	return out, err
}

// views adds to some sources what is known of each.
func (s *Service) views(ctx context.Context, tenant identity.TenantID, sources []notice.Source) ([]notice.View, error) {
	out, who := make([]notice.View, len(sources)), make([]room.Participant, len(sources))
	for i, x := range sources {
		who[i] = charge(x)
	}
	names, err := s.rooms.Names(ctx, tenant, who)
	if err != nil {
		return nil, err
	}
	for i, x := range sources {
		here, err := s.rooms.PeopleIn(ctx, tenant, x.Room, []identity.UserID{x.CreatedBy})
		if err != nil {
			return nil, err
		}
		waiting, err := s.repo.Waiting(ctx, tenant, x.ID)
		if err != nil {
			return nil, err
		}
		agents, err := s.linkedTo(ctx, x)
		if err != nil {
			return nil, err
		}
		pairing, err := s.repo.Pairing(ctx, tenant, x.ID)
		if err != nil {
			return nil, err
		}
		settings, err := s.repo.Configuration(ctx, tenant, x.ID)
		if err != nil {
			return nil, err
		}
		x.SeenAt = lastSeen(x, pairing, settings)
		pairing = pairing.Now(s.now())
		pairing.Code = ""
		out[i] = notice.View{Pairing: pairing, Settings: settings.Readiness(), Source: x, By: names[who[i]], Silent: len(here) == 0, Waiting: len(waiting), Agents: agents}
	}
	return out, nil
}

// linkedTo returns the agents of a source, with their names.
func (s *Service) linkedTo(ctx context.Context, source notice.Source) ([]notice.LinkView, error) {
	links, err := s.repo.Links(ctx, source.Tenant, source.ID)
	if err != nil || len(links) == 0 {
		return nil, err
	}
	who := make([]room.Participant, len(links))
	for i, x := range links {
		who[i] = room.Participant{User: x.Owner, Workspace: x.Workspace}
	}
	names, err := s.rooms.Names(ctx, source.Tenant, who)
	if err != nil {
		return nil, err
	}
	out := make([]notice.LinkView, len(links))
	for i, x := range links {
		out[i] = notice.LinkView{Link: x, Agent: names[who[i]]}
	}
	return out, nil
}
