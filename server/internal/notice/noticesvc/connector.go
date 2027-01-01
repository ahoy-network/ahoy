package noticesvc

import (
	"context"
	"io"
	"slices"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// lookEvery is how often an app that waits is looked for something to send.
const lookEvery = 500 * time.Millisecond

// Authenticate returns the app of a key.
func (s *Service) Authenticate(ctx context.Context, key string) (notice.Source, error) {
	source, err := s.find(ctx, notice.KindApp, key)
	if isType(err, errx.TypeNotFound) {
		return notice.Source{}, notice.ErrInvalidKey()
	}
	return source, err
}

func (s *Service) find(ctx context.Context, kind notice.Kind, secret string) (notice.Source, error) {
	tenant, hash, err := notice.ParseSecret(kind, secret)
	if err != nil {
		return notice.Source{}, err
	}
	source, err := s.repo.FindByHash(ctx, tenant, hash)
	if err == nil && source.Kind != kind || isType(err, errx.TypeNotFound) {
		return notice.Source{}, notice.ErrUnknown()
	}
	return source, err
}

// open refuses an app that nobody in the room answers for now.
func (s *Service) open(ctx context.Context, app notice.Source) error {
	standing, err := s.places.Recent(ctx, app.Tenant, app.CreatedBy)
	if err != nil {
		return err
	}
	if !standing.Has(permission.MessageSend) {
		return notice.ErrNobody()
	}
	access, err := s.rooms.Access(ctx, app.Tenant, charge(app), app.Room)
	if isType(err, errx.TypeNotFound) || isType(err, errx.TypeAuthorization) || err == nil && !access.Can(room.ActionPost) {
		return notice.ErrNobody()
	}
	return err
}

// charge is who answers for a source.
func charge(source notice.Source) room.Participant { return room.Participant{User: source.CreatedBy} }

// Say posts what an app brings.
func (s *Service) Say(ctx context.Context, app notice.Source, input notice.Incoming) (identity.MessageID, error) {
	if err := input.Validate(); err != nil {
		return identity.MessageID{}, err
	}
	input = input.Tidy()
	used, err := s.repo.Use(ctx, app.Tenant, app.ID, s.now())
	if err != nil {
		return identity.MessageID{}, err
	}
	if used > notice.AppPerMinute {
		return s.unlessSaid(ctx, app, input, notice.ErrTooMany(notice.AppPerMinute))
	}
	if input.Thread != "" {
		if used, err = s.repo.UseThread(ctx, app.Tenant, app.ID, input.Thread, s.now()); err != nil {
			return identity.MessageID{}, err
		}
		if used > notice.ThreadPerMinute {
			return s.unlessSaid(ctx, app, input, notice.ErrTooMany(notice.ThreadPerMinute))
		}
	}
	if err := s.open(ctx, app); err != nil {
		return identity.MessageID{}, err
	}
	said := notice.Said{ID: input.ID, Thread: input.Thread, Title: input.Title}
	if input.Outside() != "" {
		said.Title = "" // the thread already says who is in it
	}
	return s.post(ctx, app, said, message.Post{
		Body: input.Text, Files: input.Files, Source: app.Name, ClientKey: notice.ClientKeyFor(app.ID, input.ID),
		Outsider: input.From, OutsiderID: input.FromID, Ours: input.Ours, Quiet: input.Quiet, Wait: input.Wait, Outside: input.Outside(),
	})
}

// unlessSaid refuses a message, except one that is here already: whoever repeats
// it has to learn that it arrived.
func (s *Service) unlessSaid(ctx context.Context, app notice.Source, input notice.Incoming, refused error) (identity.MessageID, error) {
	m, err := s.said.Sent(ctx, app.Tenant, charge(app), app.Room, notice.ClientKeyFor(app.ID, input.ID))
	if isType(err, errx.TypeNotFound) {
		return identity.MessageID{}, refused
	}
	return m.ID, err
}

// StartFile announces a file that an app brings.
func (s *Service) StartFile(ctx context.Context, app notice.Source, input file.Upload) (file.File, error) {
	if err := input.Validate(); err != nil {
		return file.File{}, err
	}
	if err := s.open(ctx, app); err != nil {
		return file.File{}, err
	}
	return s.files.Start(ctx, app.Tenant, file.By{User: app.CreatedBy}, input)
}

// AppendFile adds the next part.
func (s *Service) AppendFile(ctx context.Context, app notice.Source, id identity.FileID, input file.Part) (file.File, error) {
	if err := input.Validate(); err != nil {
		return file.File{}, err
	}
	return s.files.Append(ctx, app.Tenant, file.By{User: app.CreatedBy}, id, input)
}

// Queue leaves a message for the app of its thread, if it goes outside.
func (s *Service) Queue(ctx context.Context, tenant identity.TenantID, id identity.MessageID) error {
	found, err := s.said.GetMany(ctx, tenant, []identity.MessageID{id})
	if err != nil || len(found) == 0 || found[0].DeletedAt != nil || found[0].Delivery != message.DeliveryWaiting {
		return err
	}
	m := found[0]
	t, err := s.repo.FindThread(ctx, tenant, m.Thread)
	if err == nil {
		err = s.repo.Queue(ctx, notice.Outbound{Tenant: tenant, Source: t.Source, Message: m.ID, Thread: t.Name, Position: m.Seq})
	}
	if isType(err, errx.TypeNotFound) {
		return s.messages.Delivered(ctx, tenant, m.Room, m.ID, message.Delivered{State: message.DeliveryFailed, Error: unconnected})
	}
	return err
}

const unconnected = "this conversation is no longer connected"

// Outbox returns what an app has to do as soon as there is something, or nothing
// once the time is up. Of several that wait, only the last one that asked takes
// something: the others may be of a program that is gone, and nobody would read
// what they are given. They still wait, or two programs with one key would make
// each other ask without end.
func (s *Service) Outbox(ctx context.Context, app notice.Source, upTo time.Duration) (notice.Work, error) {
	asked := s.now()
	if err := s.repo.Seen(ctx, app.Tenant, app.ID, asked); err != nil {
		return notice.Work{}, err
	}
	timeUp := time.NewTimer(upTo)
	defer timeUp.Stop()
	look := time.NewTicker(lookEvery)
	defer look.Stop()
	for {
		out, err := s.work(ctx, app, asked)
		if err != nil || len(out.Messages)+len(out.Calls) > 0 {
			return out, err
		}
		select {
		case <-look.C:
		case <-timeUp.C:
			return out, nil
		case <-ctx.Done():
			return out, ctx.Err()
		}
	}
}

// work takes what there is for the request of an app made at that time.
func (s *Service) work(ctx context.Context, app notice.Source, asked time.Time) (notice.Work, error) {
	var out notice.Work
	now, err := s.repo.Find(ctx, app.Tenant, app.ID)
	if isType(err, errx.TypeNotFound) {
		return out, notice.ErrInvalidKey() // it was removed while it waited
	}
	if err != nil || now.SeenAt == nil || !now.SeenAt.Equal(asked) {
		return out, err
	}
	if out.Messages, err = s.take(ctx, app); err != nil {
		return out, err
	}
	// A call is given once: when this fails, it was not taken.
	out.Calls, err = s.requested(ctx, app)
	return out, err
}

func (s *Service) take(ctx context.Context, app notice.Source) ([]notice.Outgoing, error) {
	at := s.now()
	taken, err := s.repo.Take(ctx, app.Tenant, app.ID, at, at.Add(notice.TakenFor), notice.AtOnce)
	if err != nil || len(taken) == 0 {
		return nil, err
	}
	said, err := s.saidIn(ctx, app, taken)
	if err != nil {
		return nil, err
	}
	who := make([]room.Participant, 0, len(said))
	for _, m := range said {
		who = append(who, m.Author.Participant)
	}
	names, err := s.rooms.Names(ctx, app.Tenant, who)
	if err != nil {
		return nil, err
	}
	out := make([]notice.Outgoing, 0, len(taken))
	for _, x := range taken {
		m, there := said[x.Message]
		if !there { // deleted before it went out
			if err := s.repo.Settle(ctx, app.Tenant, app.ID, x.Message); err != nil {
				return nil, err
			}
			continue
		}
		by := names[m.Author.Participant]
		if by.Name == "" {
			by.Name = by.Handle
		}
		out = append(out, notice.Outgoing{ID: m.ID, Thread: x.Thread, Text: m.Body, Files: m.Files, By: by.Name})
	}
	return out, nil
}

// saidIn returns the messages that are to be sent, without the deleted ones.
func (s *Service) saidIn(ctx context.Context, app notice.Source, items []notice.Outbound) (map[identity.MessageID]message.Message, error) {
	ids := make([]identity.MessageID, len(items))
	for i, x := range items {
		ids[i] = x.Message
	}
	found, err := s.said.GetMany(ctx, app.Tenant, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[identity.MessageID]message.Message, len(found))
	for _, m := range found {
		if m.DeletedAt == nil {
			out[m.ID] = m
		}
	}
	return out, nil
}

// Settle takes what became of a message. The message knows first: if this is
// cut, the app is given it again and says the same.
func (s *Service) Settle(ctx context.Context, app notice.Source, id identity.MessageID, input message.Delivered) error {
	if err := input.Validate(); err != nil {
		return err
	}
	waiting, err := s.repo.Waiting(ctx, app.Tenant, app.ID)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(waiting, func(x notice.Outbound) bool { return x.Message == id }) {
		return s.settled(ctx, app, id, input)
	}
	if err := s.delivered(ctx, app.Tenant, id, input); err != nil {
		return err
	}
	return s.repo.Settle(ctx, app.Tenant, app.ID, id)
}

// settled answers for a message that the app does not have to send now: saying
// the same again is fine, and so is one that was deleted meanwhile.
func (s *Service) settled(ctx context.Context, app notice.Source, id identity.MessageID, input message.Delivered) error {
	found, err := s.said.GetMany(ctx, app.Tenant, []identity.MessageID{id})
	if err != nil {
		return err
	}
	if len(found) == 0 || found[0].Room != app.Room || found[0].Delivery == "" {
		return notice.ErrNoMessage()
	}
	m := found[0]
	thread, err := s.repo.FindThread(ctx, app.Tenant, threadOf(m))
	if isType(err, errx.TypeNotFound) || err == nil && thread.Source != app.ID {
		return notice.ErrNoMessage()
	}
	if err != nil || m.DeletedAt != nil || m.Delivery == input.State {
		return err
	}
	return errx.Conflict("you already said that this message was " + string(m.Delivery))
}

// File returns a file of a message that the app has to send, and of no other.
func (s *Service) File(ctx context.Context, app notice.Source, id identity.FileID) (file.Info, io.ReadSeekCloser, error) {
	waiting, err := s.repo.Waiting(ctx, app.Tenant, app.ID)
	if err != nil {
		return file.Info{}, nil, err
	}
	said, err := s.saidIn(ctx, app, waiting)
	if err != nil {
		return file.Info{}, nil, err
	}
	for _, m := range said {
		if slices.Contains(m.FileIDs(), id) {
			return s.said.File(ctx, app.Tenant, charge(app), id)
		}
	}
	return file.Info{}, nil, file.NotFound()
}

// Adopt puts user in charge of a source.
func (s *Service) Adopt(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, id identity.NoticeSourceID) error {
	if err := s.manages(ctx, tenant, user, in); err != nil {
		return err
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		source, err := s.repo.Lock(ctx, tenant, in, id)
		if err != nil || source.CreatedBy == user {
			return err
		}
		from := source.CreatedBy
		source.CreatedBy = user
		if err := s.repo.Update(ctx, source); err != nil {
			return err
		}
		return s.events.Publish(ctx, notice.NewSourceAdopted(source, from, s.now()))
	})
}
