// Package draftsvc implements the draft use cases.
package draftsvc

import (
	"context"
	"errors"
	"io"
	"slices"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/draft"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

// Deps are the service's ports.
type Deps struct {
	Repository draft.Repository
	Messages   message.Queries
	Posting    message.Commands
	Rooms      room.Queries
	Workspaces workspace.Queries
	Files      file.Queries
	Sending    file.Commands
	Tx         txn.Runner
	Events     event.Publisher
}

// Service keeps the answers that wait for a person.
type Service struct {
	repo       draft.Repository
	messages   message.Queries
	posting    message.Commands
	rooms      room.Queries
	workspaces workspace.Queries
	files      file.Queries
	sending    file.Commands
	tx         txn.Runner
	events     event.Publisher
	now        func() time.Time
}

var (
	_ draft.Commands      = (*Service)(nil)
	_ draft.Queries       = (*Service)(nil)
	_ draft.AgentCommands = (*Service)(nil)
	_ draft.AgentQueries  = (*Service)(nil)
)

// New builds the service.
func New(d Deps) *Service {
	return &Service{
		repo: d.Repository, messages: d.Messages, posting: d.Posting, rooms: d.Rooms, workspaces: d.Workspaces, files: d.Files, sending: d.Sending, tx: d.Tx, events: d.Events,
		now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
	}
}

func notFound() error { return errx.NotFound("draft not found") }

// Ask asks an agent of user to prepare the answer to a message.
func (s *Service) Ask(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, id identity.MessageID, input draft.Ask) (draft.View, error) {
	if err := input.Validate(); err != nil {
		return draft.View{}, err
	}
	w, err := s.workspaces.Get(ctx, tenant, user, input.Workspace)
	if err != nil {
		return draft.View{}, err
	}
	me := room.Participant{User: user}
	access, err := s.rooms.Access(ctx, tenant, me, in)
	if err != nil {
		return draft.View{}, err
	}
	if !access.Can(room.ActionPost) {
		return draft.View{}, errx.Forbidden("your role in this conversation does not allow writing")
	}
	m, err := s.messages.Get(ctx, tenant, me, in, id)
	if err != nil {
		return draft.View{}, err
	}
	switch {
	case m.DeletedAt != nil:
		return draft.View{}, errx.Conflict("the message was deleted")
	case m.Author.User == user && !m.Notice():
		return draft.View{}, errx.Validation("an agent prepares the answer to what someone else wrote")
	}
	at := s.now()
	d := draft.Draft{
		ID: identity.NewDraftID(), Tenant: tenant, Owner: user, Workspace: w.ID, Room: in, Message: m.ID, Thread: m.Thread,
		Origin: draft.OriginAsked, State: draft.StateAsked, CreatedAt: at, UpdatedAt: at,
	}
	if d.Thread.IsZero() && (access.Room.Kind == room.KindRoom || access.Room.BetweenAgents()) {
		d.Thread = m.ID
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Lock(ctx, tenant, user); err != nil {
			return err
		}
		open, err := s.repo.List(ctx, tenant, draft.Filter{Owner: user, Message: m.ID, Origin: draft.OriginAsked, States: draft.Open()}, query.Pagination{})
		if err != nil {
			return err
		}
		for _, x := range open.Items {
			if x.Workspace == w.ID {
				d = x
				return nil
			}
			if err := s.drop(ctx, x); err != nil {
				return err
			}
		}
		if err := s.repo.Add(ctx, d); err != nil {
			return err
		}
		return s.events.Publish(ctx, draft.NewAsked(d))
	})
	if err != nil {
		return draft.View{}, err
	}
	views, err := s.views(ctx, tenant, []draft.Draft{d})
	if err != nil {
		return draft.View{}, err
	}
	if len(views) == 0 {
		return draft.View{}, notFound()
	}
	return views[0], nil
}

// drop is for a draft read under the lock.
func (s *Service) drop(ctx context.Context, d draft.Draft) error {
	next, changed, err := d.Drop(s.now())
	if err != nil || !changed {
		return err
	}
	if err := s.repo.Update(ctx, next); err != nil {
		return err
	}
	return s.events.Publish(ctx, draft.NewDropped(next, file.IDs(d.Files)))
}

// reachable is NotFound unless owner is in the room of the draft now.
func (s *Service) reachable(ctx context.Context, d draft.Draft) error {
	in, err := s.rooms.PeopleIn(ctx, d.Tenant, d.Room, []identity.UserID{d.Owner})
	if err != nil {
		return err
	}
	if len(in) == 0 {
		return notFound()
	}
	return nil
}

// change applies a change to a draft under the lock. next reports whether
// there is something to store; publish may be nil.
func (s *Service) change(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.DraftID, next func(*draft.Draft) (bool, error), publish func(draft.Draft, []identity.FileID) event.Event) (draft.Draft, error) {
	var d draft.Draft
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Lock(ctx, tenant, owner); err != nil {
			return err
		}
		var err error
		if d, err = s.repo.Find(ctx, tenant, owner, id); err != nil {
			return err
		}
		if err := s.reachable(ctx, d); err != nil {
			return err
		}
		files := d.Files
		changed, err := next(&d)
		if err != nil || !changed {
			return err
		}
		if err := s.repo.Update(ctx, d); err != nil || publish == nil {
			return err
		}
		if len(d.Files) > 0 {
			files = d.Files
		}
		return s.events.Publish(ctx, publish(d, file.IDs(files)))
	})
	return d, err
}

// Send posts a draft. Posting belongs to another domain, so it goes between two
// transactions: the first one says it is decided, and the key of the message
// lets whoever finds it halfway finish.
func (s *Service) Send(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.DraftID, input draft.Send) (draft.Draft, error) {
	if err := input.Validate(); err != nil {
		return draft.Draft{}, err
	}
	d, err := s.change(ctx, tenant, user, id, func(d *draft.Draft) (bool, error) {
		switch d.State {
		case draft.StateReady:
			if message.Clean(input.Body) == "" && len(d.Files) == 0 {
				return false, message.NothingSaid()
			}
			if d.Origin != draft.OriginAsked && len(d.Files) > 0 {
				// The rule in force now, not the one it was kept under.
				if _, err := s.fileRule(ctx, tenant, d.Agent()); err != nil {
					return false, err
				}
			}
			if d.Origin == draft.OriginAsked {
				d.ToOutside = input.Outside
			}
			body := message.Clean(input.Body)
			d.Edited = d.Edited || d.Origin != draft.OriginAsked && body != d.Body
			d.State, d.Body, d.UpdatedAt = draft.StateSending, body, s.now()
			return true, nil
		case draft.StateSending:
			return false, nil
		case draft.StateAsked:
			return false, errx.Conflict("your agent has not written this yet")
		}
		return false, errx.Conflict("this draft was already " + string(d.State))
	}, nil)
	if err != nil {
		return draft.Draft{}, err
	}
	who, post := d.Post()
	sent, err := s.posting.Post(ctx, tenant, who, d.Room, post)
	if refused(err) {
		_, back := s.change(ctx, tenant, user, id, func(d *draft.Draft) (bool, error) {
			changed := d.State == draft.StateSending
			if changed {
				d.State, d.UpdatedAt = draft.StateReady, s.now()
			}
			return changed, nil
		}, nil)
		return draft.Draft{}, errors.Join(err, back)
	}
	if err != nil {
		return draft.Draft{}, err
	}
	return s.change(ctx, tenant, user, id, func(d *draft.Draft) (bool, error) {
		if d.State == draft.StateSent {
			return false, nil
		}
		d.State, d.Sent, d.Body, d.Files, d.UpdatedAt = draft.StateSent, sent.ID, "", nil, s.now()
		if d.Origin != draft.OriginAsked {
			d.Tell = draft.TellRead
		}
		return true, nil
	}, draft.NewSent)
}

// refused tells an answer from not knowing what happened.
func refused(err error) bool {
	var e *errx.Error
	return errx.As(err, &e) && e.Type != errx.TypeInternal && e.Type != errx.TypeExternal
}

// Drop throws a draft away. Without a reason there is nothing for the agent to
// do about it, so it is not woken.
func (s *Service) Drop(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.DraftID, input draft.Decline) error {
	if err := input.Validate(); err != nil {
		return err
	}
	_, err := s.change(ctx, tenant, user, id, func(d *draft.Draft) (bool, error) {
		next, changed, err := d.Drop(s.now())
		if changed && d.Origin != draft.OriginAsked {
			next.Reason, next.Tell = message.Clean(input.Reason), draft.TellRead
			if next.Reason != "" {
				next.Tell = draft.TellWake
			}
		}
		*d = next
		return changed, err
	}, draft.NewDropped)
	return err
}

// Withdraw drops the open drafts that answer a deleted message.
func (s *Service) Withdraw(ctx context.Context, tenant identity.TenantID, id identity.MessageID) error {
	return s.dropAll(ctx, tenant, draft.Filter{Message: id})
}

// ForgetAgent drops the open drafts of a deleted agent.
func (s *Service) ForgetAgent(ctx context.Context, tenant identity.TenantID, id identity.WorkspaceID) error {
	return s.dropAll(ctx, tenant, draft.Filter{Workspace: id})
}

// ForgetHandedOver drops the open drafts of from in an agent that went to
// someone else.
func (s *Service) ForgetHandedOver(ctx context.Context, tenant identity.TenantID, from identity.UserID, id identity.WorkspaceID) error {
	return s.dropAll(ctx, tenant, draft.Filter{Owner: from, Workspace: id})
}

// ForgetRoom drops the open drafts of a deleted room.
func (s *Service) ForgetRoom(ctx context.Context, tenant identity.TenantID, id identity.RoomID) error {
	return s.dropAll(ctx, tenant, draft.Filter{Rooms: []identity.RoomID{id}})
}

func (s *Service) dropAll(ctx context.Context, tenant identity.TenantID, f draft.Filter) error {
	f.States = []draft.State{draft.StateAsked, draft.StateReady}
	for {
		found, err := s.repo.List(ctx, tenant, f, query.Pagination{Limit: query.MaxLimit})
		if err != nil || len(found.Items) == 0 {
			return err
		}
		for _, x := range found.Items {
			err := s.tx.Do(ctx, func(ctx context.Context) error {
				if err := s.repo.Lock(ctx, tenant, x.Owner); err != nil {
					return err
				}
				d, err := s.repo.Find(ctx, tenant, x.Owner, x.ID)
				if err != nil || !slices.Contains(f.States, d.State) {
					return err
				}
				return s.drop(ctx, d)
			})
			if err != nil {
				return err
			}
		}
	}
}

// Prepare writes what the owner of agent asked for.
func (s *Service) Prepare(ctx context.Context, tenant identity.TenantID, agent room.Participant, id identity.DraftID, input draft.Written) (draft.Draft, error) {
	if err := input.Validate(); err != nil {
		return draft.Draft{}, err
	}
	wanted := func(d draft.Draft) error {
		switch {
		case d.Workspace != agent.Workspace || d.Origin != draft.OriginAsked:
			return notFound()
		case d.State == draft.StateDropped:
			return errx.Conflict("your owner no longer needs this answer")
		case d.State != draft.StateAsked:
			return errx.Conflict("this answer is already with your owner")
		}
		return nil
	}
	var files []file.Info
	if len(input.Files) > 0 {
		d, err := s.repo.Find(ctx, tenant, agent.User, id)
		if err != nil {
			return draft.Draft{}, err
		}
		if err := wanted(d); err != nil {
			return draft.Draft{}, err
		}
		if _, err := s.fileRule(ctx, tenant, agent); err != nil {
			return draft.Draft{}, err
		}
		if files, err = s.sending.Claim(ctx, tenant, file.Claim{By: file.By(agent), Room: d.Room, Files: input.Files, Draft: id}); err != nil {
			return draft.Draft{}, err
		}
	}
	return s.change(ctx, tenant, agent.User, id, func(d *draft.Draft) (bool, error) {
		if err := wanted(*d); err != nil {
			return false, err
		}
		d.State, d.Body, d.Files, d.Tool, d.UpdatedAt = draft.StateReady, message.Clean(input.Body), files, input.Tool, s.now()
		return true, nil
	}, draft.NewReady)
}

// fileRule returns what agent may do with files now, and refuses one that may
// not send any.
func (s *Service) fileRule(ctx context.Context, tenant identity.TenantID, agent room.Participant) (file.AgentRule, error) {
	w, err := s.workspaces.Get(ctx, tenant, agent.User, agent.Workspace)
	if err != nil {
		return "", err
	}
	policy, err := s.files.Policy(ctx, tenant)
	if err != nil {
		return "", err
	}
	rule := policy.ForAgent(w.Files)
	if rule == file.AgentsNone {
		return rule, file.AgentsRefused()
	}
	return rule, nil
}

// Hold keeps what agent wants to post when its owner has to see it first.
func (s *Service) Hold(ctx context.Context, tenant identity.TenantID, agent room.Participant, in identity.RoomID, input message.Post, ask bool) (draft.Draft, bool, error) {
	if err := input.Validate(); err != nil {
		return draft.Draft{}, false, err
	}
	// Before looking at the setting: what was kept once is not posted by
	// sending it again.
	if d, found, err := s.held(ctx, tenant, agent, in, input.ClientKey); err != nil || found {
		return d, found, err
	}
	w, err := s.workspaces.Get(ctx, tenant, agent.User, agent.Workspace)
	if err != nil {
		return draft.Draft{}, false, err
	}
	// There is nobody to protect from what only its owner reads.
	own := false
	if !input.ToOutside && (w.ReviewAnswers || len(input.Files) > 0) {
		if own, err = s.rooms.OnlyOwner(ctx, tenant, agent, in); err != nil {
			return draft.Draft{}, false, err
		}
	}
	files := false
	if len(input.Files) > 0 {
		rule, err := s.fileRule(ctx, tenant, agent)
		if err != nil {
			return draft.Draft{}, false, err
		}
		files = rule == file.AgentsAsk && !own
	}
	review := w.ReviewAnswers && !own
	// Its owner may have said that they need not see what it writes there. Who is
	// outside is not there.
	if review && !input.ToOutside {
		access, err := s.rooms.Access(ctx, tenant, agent, in)
		if err != nil {
			return draft.Draft{}, false, err
		}
		review = !access.Member.Trusted
	}
	if !files && !ask && !review {
		return draft.Draft{}, false, nil
	}
	answer, _, err := s.messages.Answering(ctx, tenant, agent, in, input)
	if err != nil || answer.Said {
		return draft.Draft{}, false, err
	}
	if input.ToOutside && answer.To.Outside == "" {
		return draft.Draft{}, false, message.NobodyOutside()
	}
	at := s.now()
	d := draft.Draft{
		ID: identity.NewDraftID(), Tenant: tenant, Owner: agent.User, Workspace: agent.Workspace, Room: in, Message: answer.To.ID, Thread: answer.Thread,
		Origin: draft.OriginReview, State: draft.StateReady, Body: message.Clean(input.Body), Tool: input.Tool, ClientKey: input.ClientKey,
		CreatedAt: at, UpdatedAt: at, ToOutside: input.ToOutside,
	}
	if files {
		d.Origin = draft.OriginFile
	}
	if len(input.Files) > 0 {
		if d.Files, err = s.sending.Claim(ctx, tenant, file.Claim{By: file.By(agent), Room: in, Files: input.Files, Draft: d.ID}); err != nil {
			return draft.Draft{}, false, err
		}
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Lock(ctx, tenant, agent.User); err != nil {
			return err
		}
		earlier, found, err := s.held(ctx, tenant, agent, in, input.ClientKey)
		if err != nil {
			return err
		}
		if found {
			d = earlier
			return nil
		}
		if err := s.repo.Add(ctx, d); err != nil {
			return err
		}
		return s.events.Publish(ctx, draft.NewReady(d, file.IDs(d.Files)))
	})
	return d, err == nil, err
}

func (s *Service) held(ctx context.Context, tenant identity.TenantID, agent room.Participant, in identity.RoomID, key string) (draft.Draft, bool, error) {
	if key == "" {
		return draft.Draft{}, false, nil
	}
	f := draft.Filter{Owner: agent.User, Workspace: agent.Workspace, Rooms: []identity.RoomID{in}, Key: key}
	found, err := s.repo.List(ctx, tenant, f, query.Pagination{Limit: 1})
	if err != nil || len(found.Items) == 0 {
		return draft.Draft{}, false, err
	}
	return found.Items[0], true, nil
}

// Deliver notes that agent heard that there is something.
func (s *Service) Deliver(ctx context.Context, tenant identity.TenantID, agent room.Participant, ids []identity.DraftID) error {
	at := s.now()
	return s.note(ctx, tenant, agent, ids, func(d *draft.Draft) bool {
		switch {
		case d.State == draft.StateAsked && d.DeliveredAt == nil:
			d.DeliveredAt = &at
		case d.Tell == draft.TellWake:
			d.Tell = draft.TellRead
		default:
			return false
		}
		return true
	})
}

// Told notes that agent read what was decided.
func (s *Service) Told(ctx context.Context, tenant identity.TenantID, agent room.Participant, ids []identity.DraftID) error {
	return s.note(ctx, tenant, agent, ids, func(d *draft.Draft) bool {
		changed := d.Tell != draft.TellNothing
		d.Tell = draft.TellNothing
		return changed
	})
}

// note changes what agent has heard of its drafts. next reports whether it did.
func (s *Service) note(ctx context.Context, tenant identity.TenantID, agent room.Participant, ids []identity.DraftID, next func(*draft.Draft) bool) error {
	for some := range slices.Chunk(ids, query.MaxLimit) {
		err := s.tx.Do(ctx, func(ctx context.Context) error {
			if err := s.repo.Lock(ctx, tenant, agent.User); err != nil {
				return err
			}
			f := draft.Filter{Owner: agent.User, Workspace: agent.Workspace, Drafts: some}
			found, err := s.repo.List(ctx, tenant, f, query.Pagination{Limit: query.MaxLimit})
			if err != nil {
				return err
			}
			for _, d := range found.Items {
				if !next(&d) {
					continue
				}
				if err := s.repo.Update(ctx, d); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) joined(ctx context.Context, tenant identity.TenantID, user identity.UserID) ([]identity.RoomID, error) {
	in, err := s.rooms.Joined(ctx, tenant, user)
	if err != nil {
		return nil, err
	}
	out := make([]identity.RoomID, len(in))
	for i, m := range in {
		out[i] = m.Room
	}
	return out, nil
}

func (s *Service) list(ctx context.Context, tenant identity.TenantID, f draft.Filter, page query.Pagination) (query.Paginated[draft.View], error) {
	var err error
	if f.Rooms, err = s.joined(ctx, tenant, f.Owner); err != nil {
		return query.Paginated[draft.View]{}, err
	}
	found, err := s.repo.List(ctx, tenant, f, page)
	if err != nil {
		return query.Paginated[draft.View]{}, err
	}
	views, err := s.views(ctx, tenant, found.Items)
	return query.Paginated[draft.View]{Items: views, Page: found.Page}, err
}

// List returns the open drafts of user.
func (s *Service) List(ctx context.Context, tenant identity.TenantID, user identity.UserID, page query.Pagination) (query.Paginated[draft.View], error) {
	return s.list(ctx, tenant, draft.Filter{Owner: user, States: draft.Open()}, page)
}

func asked(agent room.Participant) draft.Filter {
	return draft.Filter{Owner: agent.User, Workspace: agent.Workspace, States: []draft.State{draft.StateAsked}}
}

// Asked returns what the owner of agent asked it to prepare.
func (s *Service) Asked(ctx context.Context, tenant identity.TenantID, agent room.Participant, page query.Pagination) (query.Paginated[draft.View], error) {
	return s.list(ctx, tenant, asked(agent), page)
}

// File returns a file that waits in a draft of user.
func (s *Service) File(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.DraftID, wanted identity.FileID) (file.Info, io.ReadSeekCloser, error) {
	d, err := s.repo.Find(ctx, tenant, user, id)
	if err != nil {
		return file.Info{}, nil, err
	}
	if err := s.reachable(ctx, d); err != nil {
		return file.Info{}, nil, err
	}
	return s.open(ctx, tenant, d.Files, wanted)
}

// AskedFile returns a file of a message agent was asked about.
func (s *Service) AskedFile(ctx context.Context, tenant identity.TenantID, agent room.Participant, wanted identity.FileID) (file.Info, io.ReadSeekCloser, error) {
	found, err := s.Asked(ctx, tenant, agent, query.Pagination{Limit: query.MaxLimit})
	if err != nil {
		return file.Info{}, nil, err
	}
	var files []file.Info
	for _, v := range found.Items {
		files = append(files, v.Said.Files...)
	}
	return s.open(ctx, tenant, files, wanted)
}

func (s *Service) open(ctx context.Context, tenant identity.TenantID, among []file.Info, wanted identity.FileID) (file.Info, io.ReadSeekCloser, error) {
	i := slices.IndexFunc(among, func(f file.Info) bool { return f.ID == wanted })
	if i < 0 {
		return file.Info{}, nil, file.NotFound()
	}
	content, err := s.files.Open(ctx, tenant, wanted)
	return among[i], content, err
}

// Waking returns what agent has not heard of.
func (s *Service) Waking(ctx context.Context, tenant identity.TenantID, agent room.Participant) (query.Paginated[draft.Draft], error) {
	none := query.Paginated[draft.Draft]{Items: []draft.Draft{}}
	found, err := s.workspaces.GetMany(ctx, tenant, []identity.WorkspaceID{agent.Workspace})
	if err != nil || len(found) == 0 || found[0].Deleted() || found[0].Paused {
		return none, err
	}
	f := asked(agent)
	f.Unheard = true
	if f.Rooms, err = s.joined(ctx, tenant, agent.User); err != nil {
		return none, err
	}
	out, err := s.repo.List(ctx, tenant, f, query.Pagination{Limit: query.MaxLimit})
	if err != nil {
		return none, err
	}
	decided, err := s.untold(ctx, tenant, agent, f.Rooms)
	for _, d := range decided {
		if d.Tell == draft.TellWake {
			out.Items = append(out.Items, d)
			out.Page.Total++
		}
	}
	return out, err
}

func (s *Service) untold(ctx context.Context, tenant identity.TenantID, agent room.Participant, in []identity.RoomID) ([]draft.Draft, error) {
	f := draft.Filter{Owner: agent.User, Workspace: agent.Workspace, Rooms: in, Untold: true}
	found, err := s.repo.List(ctx, tenant, f, query.Pagination{Limit: query.MaxLimit})
	return found.Items, err
}

// Decided returns what the owner of agent decided and it has not read.
func (s *Service) Decided(ctx context.Context, tenant identity.TenantID, agent room.Participant) ([]draft.Decided, error) {
	in, err := s.joined(ctx, tenant, agent.User)
	if err != nil {
		return nil, err
	}
	found, err := s.untold(ctx, tenant, agent, in)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	places, about := []identity.RoomID{}, []identity.MessageID{}
	for _, d := range found {
		places = append(places, d.Room)
		for _, id := range []identity.MessageID{d.Sent, d.Message} {
			if !id.IsZero() {
				about = append(about, id)
			}
		}
	}
	rooms, err := s.rooms.GetMany(ctx, tenant, places)
	if err != nil {
		return nil, err
	}
	said, err := s.messages.GetMany(ctx, tenant, about)
	if err != nil {
		return nil, err
	}
	messages := map[identity.MessageID]message.Message{}
	for _, m := range said {
		if m.DeletedAt == nil {
			messages[m.ID] = m
		}
	}
	out := []draft.Decided{}
	for _, d := range found {
		r := slices.IndexFunc(rooms, func(r room.Room) bool { return r.ID == d.Room })
		if r < 0 {
			continue
		}
		out = append(out, draft.Decided{Draft: d, Room: rooms[r], Said: messages[d.Sent], Answers: messages[d.Message]})
	}
	return out, nil
}

// views puts together what the drafts are about. One whose message has just
// gone is left out.
func (s *Service) views(ctx context.Context, tenant identity.TenantID, found []draft.Draft) ([]draft.View, error) {
	out := []draft.View{}
	if len(found) == 0 {
		return out, nil
	}
	messageIDs, roomIDs := []identity.MessageID{}, []identity.RoomID{}
	for _, d := range found {
		roomIDs = append(roomIDs, d.Room)
		if !d.Message.IsZero() {
			messageIDs = append(messageIDs, d.Message)
		}
	}
	answered, err := s.messages.GetMany(ctx, tenant, messageIDs)
	if err != nil {
		return nil, err
	}
	in, err := s.rooms.GetMany(ctx, tenant, roomIDs)
	if err != nil {
		return nil, err
	}
	said, rooms, who := map[identity.MessageID]message.Message{}, map[identity.RoomID]room.Room{}, []room.Participant{}
	for _, m := range answered {
		said[m.ID] = m
		who = append(who, m.Author.Participant)
	}
	for _, r := range in {
		rooms[r.ID] = r
	}
	for _, d := range found {
		who = append(who, d.Agent())
	}
	names, err := s.rooms.Names(ctx, tenant, who)
	if err != nil {
		return nil, err
	}
	for _, d := range found {
		m, known := said[d.Message]
		r, open := rooms[d.Room]
		if !open || !d.Message.IsZero() && (!known || m.DeletedAt != nil) {
			continue
		}
		v := draft.View{Draft: d, Agent: names[d.Agent()], Room: r, Said: m, By: m.Signed(names[m.Author.Participant])}
		if (len(d.Files) > 0 || d.Message.IsZero()) && r.Kind == room.KindDM {
			if v.To, err = s.rooms.Everyone(ctx, tenant, d.Room); err != nil {
				return nil, err
			}
			v.To = slices.DeleteFunc(v.To, func(p room.Profile) bool {
				return p.Participant() == d.Agent() || p.Participant() == room.Participant{User: d.Owner}
			})
		}
		out = append(out, v)
	}
	return out, nil
}
