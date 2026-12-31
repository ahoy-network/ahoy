// Package messagesvc implements message.Commands and message.Queries.
package messagesvc

import (
	"context"
	"errors"
	"io"
	"slices"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/txn"
)

// Deps are what the service needs. Rooms says who is in and what they may do.
type Deps struct {
	Repository message.Repository
	Rooms      room.Queries
	Files      file.Queries
	Sending    file.Commands
	Tx         txn.Runner
	Events     event.Publisher
}

// Service orchestrates message use cases.
type Service struct {
	repo    message.Repository
	rooms   room.Queries
	files   file.Queries
	sending file.Commands
	tx      txn.Runner
	events  event.Publisher
	now     func() time.Time
}

var (
	_ message.Commands = (*Service)(nil)
	_ message.Queries  = (*Service)(nil)
)

// New builds the service.
func New(d Deps) *Service {
	return &Service{
		repo: d.Repository, rooms: d.Rooms, files: d.Files, sending: d.Sending, tx: d.Tx, events: d.Events,
		now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
	}
}

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

func isNotFound(err error) bool {
	var ex *errx.Error
	return errors.As(err, &ex) && ex.Type == errx.TypeNotFound
}

// Post says something in a room.
func (s *Service) Post(ctx context.Context, tenant identity.TenantID, who room.Participant, in identity.RoomID, input message.Post) (message.View, error) {
	if err := input.Validate(); err != nil {
		return message.View{}, err
	}
	access, err := s.rooms.Access(ctx, tenant, who, in)
	if err != nil {
		return message.View{}, err
	}
	if !access.Can(room.ActionPost) {
		return message.View{}, errx.Forbidden("your role in this conversation does not allow writing")
	}
	m := message.Message{
		ID: identity.NewMessageID(), Tenant: tenant, Room: in, Thread: input.Thread, Body: message.Clean(input.Body), ClientKey: input.ClientKey,
		Author:       message.Author{Tenant: access.Member.MemberTenant, Participant: who, Tool: input.Tool},
		PreparedWith: input.PreparedWith, Reviewed: input.Reviewed, Source: input.Source, Scheduled: input.Scheduled,
		Outsider: input.Outsider, OutsiderID: input.OutsiderID, Via: input.Via, Ours: input.Ours, Quiet: input.Quiet, Outside: input.Outside,
	}
	if input.ToOutside {
		if err := s.mayWriteOutside(ctx, tenant, in, who, input.Thread); err != nil {
			return message.View{}, err
		}
		m.Delivery = message.DeliveryWaiting
	}
	// A notice calls nobody: whoever writes its text is outside of the team.
	if !m.Notice() {
		if m.Mentions, err = s.mentions(ctx, tenant, in, m.Body); err != nil {
			return message.View{}, err
		}
	}
	if len(input.Files) > 0 {
		// Files of a message already sent cannot be claimed again.
		if m.ClientKey != "" {
			sent, err := s.repo.FindByKey(ctx, tenant, in, who, m.ClientKey)
			if err == nil {
				return s.view(ctx, access, sent)
			}
			if !isNotFound(err) {
				return message.View{}, err
			}
		}
		claim := file.Claim{By: file.By(who), Room: in, Files: input.Files, Draft: input.Draft, ToOwner: access.Room.WithOwner(who)}
		if m.Files, err = s.sending.Claim(ctx, tenant, claim); err != nil {
			return message.View{}, err
		}
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		stream, err := s.repo.Lock(ctx, tenant, in)
		if err != nil {
			return err
		}
		if m.ClientKey != "" {
			sent, err := s.repo.FindByKey(ctx, tenant, in, who, m.ClientKey)
			if err == nil {
				m = sent
				return nil
			}
			if !isNotFound(err) {
				return err
			}
		}
		if m.Thread.IsZero() && access.Room.BetweenAgents() && !who.Workspace.IsZero() {
			if m.Thread, err = s.answering(ctx, stream, who, !input.ToSomeone); err != nil {
				return err
			}
		}
		stream.Seq++
		stream.Rev++
		m.Seq, m.Rev, m.CreatedAt = stream.Seq, stream.Rev, s.now()
		if !m.Thread.IsZero() {
			root, err := s.repo.Find(ctx, tenant, in, m.Thread)
			if err != nil {
				return err
			}
			if !root.Thread.IsZero() {
				return errx.Validation("reply to the message that started the thread").WithDetail("field", "thread_id")
			}
			m.Outside = root.Outside
			root.Replies++
			root.LastReplyAt = &m.CreatedAt
			if err := s.touch(ctx, &stream, &root); err != nil {
				return err
			}
		}
		if err := s.repo.Add(ctx, m); err != nil {
			return err
		}
		if err := s.repo.UpdateStream(ctx, stream); err != nil {
			return err
		}
		return s.events.Publish(ctx, message.NewPosted(m, access.Room.Label(), stream.Rev))
	})
	if err != nil {
		return message.View{}, err
	}
	return s.view(ctx, access, m)
}

// Edit rewrites a message.
func (s *Service) Edit(ctx context.Context, tenant identity.TenantID, who room.Participant, in identity.RoomID, id identity.MessageID, input message.Edit) (message.View, error) {
	if err := input.Validate(); err != nil {
		return message.View{}, err
	}
	access, err := s.rooms.Access(ctx, tenant, who, in)
	if err != nil {
		return message.View{}, err
	}
	body := message.Clean(input.Body)
	mentions, err := s.mentions(ctx, tenant, in, body)
	if err != nil {
		return message.View{}, err
	}
	var m message.Message
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		stream, err := s.repo.Lock(ctx, tenant, in)
		if err != nil {
			return err
		}
		if m, err = s.repo.Find(ctx, tenant, in, id); err != nil {
			return err
		}
		switch {
		case m.DeletedAt != nil:
			return errx.Conflict("the message was deleted")
		case !m.Can(access, message.ActionEdit):
			return errx.Forbidden("only who wrote a message can edit it")
		case body == "" && len(m.Files) == 0:
			return message.NothingSaid()
		case m.Body == body:
			return nil
		}
		now := s.now()
		m.Body, m.Mentions, m.EditedAt = body, mentions, &now
		if err := s.touch(ctx, &stream, &m); err != nil {
			return err
		}
		if err := s.repo.UpdateStream(ctx, stream); err != nil {
			return err
		}
		return s.events.Publish(ctx, message.NewEdited(m, access.Room.Label(), stream.Rev, now))
	})
	if err != nil {
		return message.View{}, err
	}
	return s.view(ctx, access, m)
}

// Delete erases the text and the files of a message.
func (s *Service) Delete(ctx context.Context, tenant identity.TenantID, who room.Participant, in identity.RoomID, id identity.MessageID) error {
	access, err := s.rooms.Access(ctx, tenant, who, in)
	if err != nil {
		return err
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		stream, err := s.repo.Lock(ctx, tenant, in)
		if err != nil {
			return err
		}
		m, err := s.repo.Find(ctx, tenant, in, id)
		if err != nil || m.DeletedAt != nil {
			return err
		}
		if !m.Can(access, message.ActionDelete) {
			return errx.Forbidden("you cannot delete this message")
		}
		now, files := s.now(), m.FileIDs()
		m.Body, m.Files, m.Mentions, m.DeletedAt = "", nil, nil, &now
		if err := s.touch(ctx, &stream, &m); err != nil {
			return err
		}
		if !m.Thread.IsZero() {
			root, err := s.repo.Find(ctx, tenant, in, m.Thread)
			if err != nil {
				return err
			}
			root.Replies--
			if err := s.touch(ctx, &stream, &root); err != nil {
				return err
			}
		}
		if err := s.repo.UpdateStream(ctx, stream); err != nil {
			return err
		}
		by := event.Actor{Tenant: access.Member.MemberTenant, User: who.User, Workspace: who.Workspace}
		return s.events.Publish(ctx, message.NewDeleted(m, files, access.Room.Label(), stream.Rev, by, now))
	})
}

// touch stores a changed message under the next revision.
func (s *Service) touch(ctx context.Context, stream *message.Stream, m *message.Message) error {
	stream.Rev++
	m.Rev = stream.Rev
	return s.repo.Update(ctx, *m)
}

// MarkRead records how far user has read.
func (s *Service) MarkRead(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, seq int64) error {
	if seq < 0 {
		return errx.Validation("seq must not be negative").WithDetail("field", "seq")
	}
	if _, err := s.rooms.Access(ctx, tenant, room.Participant{User: user}, in); err != nil {
		return err
	}
	return s.repo.MarkRead(ctx, tenant, in, user, seq)
}

// Get returns one message.
func (s *Service) Get(ctx context.Context, tenant identity.TenantID, who room.Participant, in identity.RoomID, id identity.MessageID) (message.View, error) {
	access, err := s.rooms.Access(ctx, tenant, who, in)
	if err != nil {
		return message.View{}, err
	}
	m, err := s.repo.Find(ctx, tenant, in, id)
	if err != nil {
		return message.View{}, err
	}
	return s.view(ctx, access, m)
}

// File returns a file of a message.
func (s *Service) File(ctx context.Context, tenant identity.TenantID, who room.Participant, id identity.FileID) (file.Info, io.ReadSeekCloser, error) {
	f, err := s.readable(ctx, tenant, who, id)
	if err != nil {
		return file.Info{}, nil, err
	}
	content, err := s.files.Open(ctx, tenant, id)
	return f, content, err
}

// Thumbnail returns a file of a message, small if it can be.
func (s *Service) Thumbnail(ctx context.Context, tenant identity.TenantID, who room.Participant, id identity.FileID) (file.Info, io.ReadSeekCloser, error) {
	if _, err := s.readable(ctx, tenant, who, id); err != nil {
		return file.Info{}, nil, err
	}
	return s.files.Thumbnail(ctx, tenant, id)
}

// readable is NotFound unless who may read the message that has the file.
func (s *Service) readable(ctx context.Context, tenant identity.TenantID, who room.Participant, id identity.FileID) (file.Info, error) {
	m, err := s.repo.FindByFile(ctx, tenant, id)
	if isNotFound(err) {
		return file.Info{}, file.NotFound()
	}
	if err != nil {
		return file.Info{}, err
	}
	if _, err := s.rooms.Access(ctx, tenant, who, m.Room); err != nil {
		var ex *errx.Error
		if errx.As(err, &ex) && (ex.Type == errx.TypeAuthorization || ex.Type == errx.TypeNotFound) {
			err = file.NotFound()
		}
		return file.Info{}, err
	}
	i := slices.IndexFunc(m.Files, func(f file.Info) bool { return f.ID == id })
	if i < 0 {
		return file.Info{}, file.NotFound()
	}
	return m.Files[i], nil
}

// List returns part of the conversation, or of a thread.
func (s *Service) List(ctx context.Context, tenant identity.TenantID, who room.Participant, in identity.RoomID, r message.Range) (message.Page, error) {
	access, err := s.rooms.Access(ctx, tenant, who, in)
	if err != nil {
		return message.Page{}, err
	}
	// Read before the messages: what changes in between is then asked again,
	// never missed.
	stream, err := s.repo.Stream(ctx, tenant, in)
	if err != nil {
		return message.Page{}, err
	}
	r.Limit = query.Pagination{Limit: r.Limit}.Normalize().Limit
	found, more, err := s.repo.List(ctx, tenant, in, r)
	if err != nil {
		return message.Page{}, err
	}
	items, err := s.views(ctx, access, found)
	return message.Page{Items: items, More: more, Rev: stream.Rev, Seq: stream.Seq}, err
}

// Changes returns what was added or changed after a revision.
func (s *Service) Changes(ctx context.Context, tenant identity.TenantID, who room.Participant, in identity.RoomID, after int64, limit int) (message.Page, error) {
	access, err := s.rooms.Access(ctx, tenant, who, in)
	if err != nil {
		return message.Page{}, err
	}
	stream, err := s.repo.Stream(ctx, tenant, in)
	if err != nil {
		return message.Page{}, err
	}
	found, more, err := s.repo.Changes(ctx, tenant, in, after, query.Pagination{Limit: limit}.Normalize().Limit)
	if err != nil {
		return message.Page{}, err
	}
	rev := after
	if len(found) > 0 {
		rev = found[len(found)-1].Rev
	}
	items, err := s.views(ctx, access, found)
	return message.Page{Items: items, More: more, Rev: rev, Seq: stream.Seq}, err
}

// Unread returns the rooms where user has something to read.
func (s *Service) Unread(ctx context.Context, tenant identity.TenantID, user identity.UserID) ([]message.Unread, error) {
	joined, err := s.rooms.Joined(ctx, tenant, user)
	if err != nil {
		return nil, err
	}
	ids, in := make([]identity.RoomID, len(joined)), make([]message.Membership, len(joined))
	for i, m := range joined {
		ids[i] = m.Room
	}
	rooms, err := s.rooms.GetMany(ctx, tenant, ids)
	if err != nil {
		return nil, err
	}
	between := map[identity.RoomID]bool{}
	for _, r := range rooms {
		between[r.ID] = r.BetweenAgents()
	}
	for i, m := range joined {
		in[i] = message.Membership{Room: m.Room, Since: m.JoinedAt, OnlyPeople: between[m.Room]}
	}
	return s.repo.Unread(ctx, tenant, user, in)
}

// ReadUpTo returns how far user has read.
func (s *Service) ReadUpTo(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID) (int64, error) {
	return s.repo.ReadUpTo(ctx, tenant, in, user)
}

// GetMany returns messages for another domain, whoever may read them.
func (s *Service) GetMany(ctx context.Context, tenant identity.TenantID, ids []identity.MessageID) ([]message.Message, error) {
	return s.repo.FindMany(ctx, tenant, ids)
}

// Sent returns the message that who posted with a client key.
func (s *Service) Sent(ctx context.Context, tenant identity.TenantID, who room.Participant, in identity.RoomID, key string) (message.Message, error) {
	return s.repo.FindByKey(ctx, tenant, in, who, key)
}

// TookPart returns the agents that are in the thread of m, for another domain.
func (s *Service) TookPart(ctx context.Context, m message.Message, agents []identity.WorkspaceID) ([]identity.WorkspaceID, error) {
	return s.repo.TookPart(ctx, m, agents)
}

// Outsiders returns who wrote from outside in a thread, for another domain.
func (s *Service) Outsiders(ctx context.Context, tenant identity.TenantID, thread identity.MessageID) ([]message.Outsider, error) {
	return s.repo.Outsiders(ctx, tenant, thread)
}

func (s *Service) mentions(ctx context.Context, tenant identity.TenantID, in identity.RoomID, body string) ([]message.Mention, error) {
	if !message.HasMentions(body) {
		return nil, nil
	}
	members, err := s.rooms.Everyone(ctx, tenant, in)
	return message.MentionsIn(body, members), err
}

func (s *Service) view(ctx context.Context, access room.Access, m message.Message) (message.View, error) {
	views, err := s.views(ctx, access, []message.Message{m})
	if err != nil {
		return message.View{}, err
	}
	return views[0], nil
}

// views puts names to the authors, and what the reader may do.
func (s *Service) views(ctx context.Context, access room.Access, found []message.Message) ([]message.View, error) {
	who := make([]room.Participant, len(found))
	for i, m := range found {
		who[i] = m.Author.Participant
		if !m.PreparedWith.IsZero() {
			who = append(who, helperOf(m))
		}
	}
	names, err := s.rooms.Names(ctx, access.Room.Tenant, who)
	if err != nil {
		return nil, err
	}
	out := make([]message.View, len(found))
	for i, m := range found {
		out[i] = message.View{Message: m, By: m.Signed(names[who[i]]), Actions: m.Allowed(access)}
		if !m.PreparedWith.IsZero() {
			out[i].With = names[helperOf(m)]
		}
	}
	return out, nil
}

func helperOf(m message.Message) room.Participant {
	return room.Participant{User: m.Author.User, Workspace: m.PreparedWith}
}
