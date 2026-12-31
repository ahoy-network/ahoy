// Package inboxsvc implements inbox.Commands and inbox.Queries.
package inboxsvc

import (
	"context"
	"slices"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/inbox"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

// Deps are what the service needs.
type Deps struct {
	Repository inbox.Repository
	Messages   message.Queries
	Rooms      room.Queries
	Workspaces workspace.Queries
	Notices    notice.Queries // who hears each source
	Tx         txn.Runner
	Events     event.Publisher
}

// Service orchestrates inbox use cases.
type Service struct {
	repo       inbox.Repository
	messages   message.Queries
	rooms      room.Queries
	workspaces workspace.Queries
	notices    notice.Queries
	tx         txn.Runner
	events     event.Publisher
	now        func() time.Time
}

var (
	_ inbox.Commands      = (*Service)(nil)
	_ inbox.AgentCommands = (*Service)(nil)
	_ inbox.AgentQueries  = (*Service)(nil)
	_ inbox.Queries       = (*Service)(nil)
)

// New builds the service.
func New(d Deps) *Service {
	return &Service{
		repo: d.Repository, messages: d.Messages, rooms: d.Rooms, workspaces: d.Workspaces, notices: d.Notices, tx: d.Tx, events: d.Events,
		now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
	}
}

// Receive puts a message in the inbox of the agents it is for.
func (s *Service) Receive(ctx context.Context, tenant identity.TenantID, id identity.MessageID) error {
	return s.receive(ctx, tenant, id, false)
}

// ReceiveEdit does it only for the agents the message mentions.
func (s *Service) ReceiveEdit(ctx context.Context, tenant identity.TenantID, id identity.MessageID) error {
	return s.receive(ctx, tenant, id, true)
}

func (s *Service) receive(ctx context.Context, tenant identity.TenantID, id identity.MessageID, mentionsOnly bool) error {
	m, found, err := s.message(ctx, tenant, id)
	if err != nil || !found {
		return err
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Lock(ctx, tenant, m.Room); err != nil {
			return err
		}
		// Again under the lock: a deletion or someone leaving is either seen
		// here, or withdraws afterwards what is added here.
		m, found, err := s.message(ctx, tenant, id)
		if err != nil || !found || m.DeletedAt != nil {
			return err
		}
		r, found, err := s.room(ctx, tenant, m.Room)
		if err != nil || !found {
			return err
		}
		at, author := s.now(), event.Actor{Tenant: m.Author.Tenant, User: m.Author.User, Workspace: m.Author.Workspace}
		if err := s.reopen(ctx, m, r, author, at); err != nil {
			return err
		}
		members, err := s.rooms.Everyone(ctx, tenant, m.Room)
		if err != nil {
			return err
		}
		root, err := s.rootOf(ctx, m)
		if err != nil {
			return err
		}
		going, err := s.goingOn(ctx, r, m, members)
		if err != nil {
			return err
		}
		linked, err := s.linked(ctx, m, root)
		if err != nil {
			return err
		}
		reasons, ids := map[identity.WorkspaceID]inbox.Reason{}, []identity.WorkspaceID{}
		for _, a := range members {
			t := takes{going: slices.Contains(going, a.Workspace), linked: linked[a.Participant()]}
			if reason := reasonFor(a.Member, r, m, root, t, mentionsOnly); reason != "" {
				reasons[a.Workspace] = reason
				ids = append(ids, a.Workspace)
			}
		}
		if len(ids) == 0 {
			return nil
		}
		agents, err := s.workspaces.GetMany(ctx, tenant, ids)
		if err != nil {
			return err
		}
		for _, w := range agents {
			if w.Deleted() {
				continue
			}
			state, hold := inbox.Decide(w, r, m, reasons[w.ID])
			item := inbox.Item{
				ID: identity.NewInboxItemID(), Tenant: tenant, Owner: w.Owner, Workspace: w.ID, Room: r.ID, Message: m.ID, Thread: inbox.ThreadOf(m, r),
				Reason: reasons[w.ID], State: state, Hold: hold, Version: inbox.VersionOf(m), CreatedAt: at, UpdatedAt: at,
			}
			added, err := s.repo.Add(ctx, item)
			if err != nil {
				return err
			}
			if !added {
				continue
			}
			if err := s.events.Publish(ctx, inbox.NewReceived(item, author)); err != nil {
				return err
			}
		}
		return nil
	})
}

// reopen asks for approval again where m was approved with another text, even
// if it no longer mentions the agent.
func (s *Service) reopen(ctx context.Context, m message.Message, r room.Room, author event.Actor, at time.Time) error {
	items, err := s.repo.OfMessage(ctx, m.Tenant, m.Room, m.ID)
	if err != nil || len(items) == 0 {
		return err
	}
	ids := make([]identity.WorkspaceID, len(items))
	for n, i := range items {
		ids[n] = i.Workspace
	}
	found, err := s.workspaces.GetMany(ctx, m.Tenant, ids)
	if err != nil {
		return err
	}
	agents := map[identity.WorkspaceID]workspace.Workspace{}
	for _, w := range found {
		if !w.Deleted() {
			agents[w.ID] = w
		}
	}
	for _, i := range items {
		w, known := agents[i.Workspace]
		if !known {
			continue
		}
		next, changed := i.Reopen(m, w, r, at)
		if !changed {
			continue
		}
		if err := s.repo.Update(ctx, next); err != nil {
			return err
		}
		if err := s.events.Publish(ctx, inbox.NewReopened(next, author)); err != nil {
			return err
		}
	}
	return nil
}

// rootOf returns what m replies to; an empty message outside a thread.
func (s *Service) rootOf(ctx context.Context, m message.Message) (message.Message, error) {
	if m.Thread.IsZero() {
		return message.Message{}, nil
	}
	root, _, err := s.message(ctx, m.Tenant, m.Thread)
	return root, err
}

// goingOn returns the bots among members of r that m goes on with.
func (s *Service) goingOn(ctx context.Context, r room.Room, m message.Message, members []room.Profile) ([]identity.WorkspaceID, error) {
	if r.Kind == room.KindDM || !m.GoesOn() {
		return nil, nil
	}
	bots := []identity.WorkspaceID{}
	for _, a := range members {
		if a.Bot {
			bots = append(bots, a.Workspace)
		}
	}
	if len(bots) == 0 {
		return nil, nil
	}
	return s.messages.TookPart(ctx, m, bots)
}

// linked returns the agents that were given the source of a thread, or of m.
// They hear what it brings and what people say about it.
func (s *Service) linked(ctx context.Context, m, root message.Message) (map[room.Participant]bool, error) {
	source := m.Via
	if source.IsZero() {
		source = root.Via
	}
	if source.IsZero() || m.Ours || m.Quiet || !m.Author.Workspace.IsZero() {
		return nil, nil
	}
	links, err := s.notices.Listening(ctx, m.Tenant, source)
	if err != nil {
		return nil, err
	}
	out := map[room.Participant]bool{}
	for _, x := range links {
		out[room.Participant{User: x.Owner, Workspace: x.Workspace}] = true
	}
	return out, nil
}

// takes is what an agent has to do with a message, besides the rule of its owner
// for the room.
type takes struct {
	going  bool // it is one of goingOn
	linked bool // it was given what brings it
}

// reasonFor is why m, which replies to root, is for a member of r; empty when
// it is not.
func reasonFor(a room.Member, r room.Room, m, root message.Message, t takes, mentionsOnly bool) inbox.Reason {
	if a.Kind != room.KindAgent || a.Participant() == m.Author.Participant {
		return ""
	}
	if slices.ContainsFunc(m.Mentions, func(x message.Mention) bool { return x.Participant == a.Participant() }) {
		return inbox.ReasonMention
	}
	// What was said before the agent came in was not for it.
	if mentionsOnly || a.JoinedAt.After(m.CreatedAt) {
		return ""
	}
	if r.Kind == room.KindDM {
		return inbox.ReasonDM
	}
	if a.Participant() == root.Author.Participant {
		return inbox.ReasonReply
	}
	if t.linked || m.Reaches(a, root) && (m.Notice() || root.Notice()) {
		return inbox.ReasonNotice
	}
	if t.going {
		return inbox.ReasonThread
	}
	if m.Reaches(a, root) || r.WakeMode == room.WakeAlways && !m.Notice() {
		return inbox.ReasonAlways
	}
	return ""
}

// Withdraw takes a deleted message out of every inbox.
func (s *Service) Withdraw(ctx context.Context, tenant identity.TenantID, in identity.RoomID, id identity.MessageID) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Lock(ctx, tenant, in); err != nil {
			return err
		}
		gone, err := s.repo.DeleteMessage(ctx, tenant, in, id)
		if err != nil {
			return err
		}
		return s.withdrawn(ctx, gone)
	})
}

// Leave empties what an agent was sent in a room it is no longer in.
func (s *Service) Leave(ctx context.Context, tenant identity.TenantID, in identity.RoomID, agent identity.WorkspaceID) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Lock(ctx, tenant, in); err != nil {
			return err
		}
		members, err := s.rooms.Everyone(ctx, tenant, in)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(members, func(m room.Profile) bool { return m.Workspace == agent }) {
			return nil // it came back
		}
		gone, err := s.repo.DeleteAgent(ctx, tenant, in, agent)
		if err != nil {
			return err
		}
		return s.withdrawn(ctx, gone)
	})
}

// Follow gives what the agent was sent in a room to the owner of its
// membership, as it is under the room's lock.
func (s *Service) Follow(ctx context.Context, tenant identity.TenantID, in identity.RoomID, agent identity.WorkspaceID) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Lock(ctx, tenant, in); err != nil {
			return err
		}
		members, err := s.rooms.Everyone(ctx, tenant, in)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(members, func(m room.Profile) bool { return m.Kind == room.KindAgent && m.Workspace == agent })
		if i < 0 {
			return nil // it left, and Leave empties what it had
		}
		return s.repo.Reassign(ctx, tenant, in, agent, members[i].User)
	})
}

func (s *Service) withdrawn(ctx context.Context, gone []inbox.Item) error {
	at := s.now()
	for _, i := range gone {
		if err := s.events.Publish(ctx, inbox.NewWithdrawn(i, at)); err != nil {
			return err
		}
	}
	return nil
}

// Act does what the owner of the agent decided about an item.
func (s *Service) Act(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.InboxItemID, decision inbox.Decision) (inbox.View, error) {
	if err := decision.Validate(); err != nil {
		return inbox.View{}, err
	}
	return s.decide(ctx, tenant, user, identity.WorkspaceID{}, id, decision)
}

// Acknowledge closes an item for the agent it was sent to.
func (s *Service) Acknowledge(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID, id identity.InboxItemID) (inbox.View, error) {
	if workspace.IsZero() {
		return inbox.View{}, notFound()
	}
	return s.decide(ctx, tenant, owner, workspace, id, inbox.Decision{Action: inbox.ActionAck})
}

// decide applies a decision of the owner. With a workspace it is the agent's:
// only its own items that are pending or acknowledged are its to close.
func (s *Service) decide(ctx context.Context, tenant identity.TenantID, user identity.UserID, workspace identity.WorkspaceID, id identity.InboxItemID, decision inbox.Decision) (inbox.View, error) {
	item, err := s.repo.Find(ctx, tenant, user, id)
	if err != nil {
		return inbox.View{}, err
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Lock(ctx, tenant, item.Room); err != nil {
			return err
		}
		if item, err = s.repo.Find(ctx, tenant, user, id); err != nil {
			return err
		}
		if !workspace.IsZero() {
			if err := s.ownAgentItem(ctx, tenant, user, workspace, item); err != nil {
				return err
			}
		}
		in, err := s.rooms.PeopleIn(ctx, tenant, item.Room, []identity.UserID{user})
		if err != nil {
			return err
		}
		r, inRoom, err := s.room(ctx, tenant, item.Room)
		if err != nil {
			return err
		}
		m, said, err := s.message(ctx, tenant, item.Message)
		if err != nil {
			return err
		}
		agents, err := s.workspaces.GetMany(ctx, tenant, []identity.WorkspaceID{item.Workspace})
		if err != nil {
			return err
		}
		if len(in) == 0 || !inRoom || !said || m.DeletedAt != nil || len(agents) == 0 || agents[0].Deleted() {
			return notFound()
		}
		next, changed, err := item.Apply(decision, m, agents[0], r, s.now())
		if err != nil || !changed {
			return err
		}
		item = next
		if err := s.repo.Update(ctx, item); err != nil {
			return err
		}
		return s.events.Publish(ctx, inbox.NewDecided(item, decision.Action))
	})
	if err != nil {
		return inbox.View{}, err
	}
	views, err := s.views(ctx, tenant, []inbox.Item{item})
	if err != nil {
		return inbox.View{}, err
	}
	if len(views) == 0 {
		return inbox.View{}, notFound()
	}
	return views[0], nil
}

func notFound() error { return errx.NotFound("inbox item not found") }

// List returns what user's agents were sent in the rooms user is in.
func (s *Service) List(ctx context.Context, tenant identity.TenantID, user identity.UserID, filter inbox.Filter, page query.Pagination) (query.Paginated[inbox.View], error) {
	if err := filter.Validate(); err != nil {
		return query.Paginated[inbox.View]{}, err
	}
	joined, err := s.rooms.Joined(ctx, tenant, user)
	if err != nil {
		return query.Paginated[inbox.View]{}, err
	}
	rooms := make([]identity.RoomID, len(joined))
	for i, m := range joined {
		rooms[i] = m.Room
	}
	found, err := s.repo.List(ctx, tenant, user, rooms, filter, page)
	if err != nil {
		return query.Paginated[inbox.View]{}, err
	}
	views, err := s.views(ctx, tenant, found.Items)
	return query.Paginated[inbox.View]{Items: views, Page: found.Page}, err
}

// Receipts returns what happened to a message in each agent's inbox, to who
// wrote it.
func (s *Service) Receipts(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, id identity.MessageID) ([]inbox.Receipt, error) {
	inRoom, err := s.rooms.PeopleIn(ctx, tenant, in, []identity.UserID{user})
	if err != nil {
		return nil, err
	}
	m, found, err := s.message(ctx, tenant, id)
	if err != nil {
		return nil, err
	}
	// For an agent's message, Author.User is its owner.
	if len(inRoom) == 0 || !found || m.Room != in || m.DeletedAt != nil || m.Author.User != user || m.Notice() {
		return nil, errx.NotFound("message not found")
	}
	items, err := s.repo.OfMessage(ctx, tenant, in, id)
	if err != nil {
		return nil, err
	}
	who := make([]room.Participant, len(items))
	for n, i := range items {
		who[n] = room.Participant{User: i.Owner, Workspace: i.Workspace}
	}
	names, err := s.rooms.Names(ctx, tenant, who)
	if err != nil {
		return nil, err
	}
	out := make([]inbox.Receipt, len(items))
	for n, i := range items {
		out[n] = inbox.Receipt{Workspace: i.Workspace, Agent: names[who[n]], State: i.ReceiptFor(i.Owner == user)}
	}
	return out, nil
}

// ownAgentItem is NotFound unless the item is the agent's, is not waiting for
// its owner, and the agent is still in the room.
func (s *Service) ownAgentItem(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID, item inbox.Item) error {
	if item.Workspace != workspace || !slices.Contains([]inbox.State{inbox.StatePending, inbox.StateAcked}, item.State) {
		return notFound()
	}
	joined, err := s.rooms.JoinedAgent(ctx, tenant, owner, workspace)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(joined, func(m room.Member) bool { return m.Room == item.Room }) {
		return notFound()
	}
	return nil
}

// ListForAgent returns what one agent of owner was sent.
func (s *Service) ListForAgent(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID, place int, state inbox.State, page query.Pagination) (query.Paginated[inbox.View], error) {
	if state != inbox.StatePending && state != inbox.StateAcked {
		return query.Paginated[inbox.View]{}, errx.Validation("state must be pending or acked").WithDetail("field", "state")
	}
	joined, err := s.rooms.JoinedAgent(ctx, tenant, owner, workspace)
	if err != nil {
		return query.Paginated[inbox.View]{}, err
	}
	rooms := make([]identity.RoomID, len(joined))
	for i, m := range joined {
		rooms[i] = m.Room
	}
	found, err := s.repo.List(ctx, tenant, owner, rooms, inbox.Filter{State: state, Workspace: workspace, Place: place}, page)
	if err != nil {
		return query.Paginated[inbox.View]{}, err
	}
	views, err := s.views(ctx, tenant, found.Items)
	return query.Paginated[inbox.View]{Items: views, Page: found.Page}, err
}

// Read returns some items of one agent of owner.
func (s *Service) Read(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID, items []identity.InboxItemID) ([]inbox.View, error) {
	if len(items) == 0 || workspace.IsZero() {
		return []inbox.View{}, nil
	}
	joined, err := s.rooms.JoinedAgent(ctx, tenant, owner, workspace)
	if err != nil {
		return nil, err
	}
	rooms := make([]identity.RoomID, len(joined))
	for i, m := range joined {
		rooms[i] = m.Room
	}
	found, err := s.repo.List(ctx, tenant, owner, rooms, inbox.Filter{Workspace: workspace, Items: items}, query.Pagination{Limit: query.MaxLimit})
	if err != nil {
		return nil, err
	}
	return s.views(ctx, tenant, slices.DeleteFunc(found.Items, func(i inbox.Item) bool {
		return i.State != inbox.StatePending && i.State != inbox.StateAcked
	}))
}

// Waking returns what has to wake one agent of owner.
func (s *Service) Waking(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID, place int) (query.Paginated[inbox.Item], error) {
	awake, err := s.awake(ctx, tenant, owner, workspace)
	if err != nil || len(awake) == 0 {
		return query.Paginated[inbox.Item]{Items: []inbox.Item{}}, err
	}
	return s.repo.List(ctx, tenant, owner, awake, inbox.Filter{Workspace: workspace, Waking: true, Place: place}, query.Pagination{Limit: query.MaxLimit})
}

// Share gives an environment of a bot the conversations it has room for.
func (s *Service) Share(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID, share inbox.Share) error {
	if err := share.Validate(); err != nil {
		return err
	}
	awake, err := s.awake(ctx, tenant, owner, workspace)
	if err != nil || len(awake) == 0 {
		return err
	}
	takes := func(ctx context.Context) ([]inbox.Conversation, error) {
		open, err := s.repo.Open(ctx, tenant, owner, workspace, awake)
		return share.Takes(open, s.now()), err
	}
	// It is asked all the time, and there is seldom something to take.
	if some, err := takes(ctx); err != nil || len(some) == 0 {
		return err
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.LockAgent(ctx, tenant, workspace); err != nil {
			return err
		}
		some, err := takes(ctx)
		if err != nil {
			return err
		}
		for _, c := range some {
			if err := s.repo.Take(ctx, tenant, workspace, c); err != nil {
				return err
			}
		}
		return nil
	})
}

// awake returns the rooms where an agent of owner may wake now.
func (s *Service) awake(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID) ([]identity.RoomID, error) {
	joined, err := s.rooms.JoinedAgent(ctx, tenant, owner, workspace)
	if err != nil || len(joined) == 0 {
		return nil, err
	}
	agents, err := s.workspaces.GetMany(ctx, tenant, []identity.WorkspaceID{workspace})
	if err != nil || len(agents) == 0 || agents[0].Deleted() {
		return nil, err
	}
	ids := make([]identity.RoomID, len(joined))
	for i, m := range joined {
		ids[i] = m.Room
	}
	in, err := s.rooms.GetMany(ctx, tenant, ids)
	if err != nil {
		return nil, err
	}
	awake := []identity.RoomID{}
	for _, r := range in {
		if inbox.Held(agents[0], r) == inbox.HoldNone {
			awake = append(awake, r.ID)
		}
	}
	return awake, nil
}

// Deliver notes that the agent heard of items.
func (s *Service) Deliver(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID, items []identity.InboxItemID) error {
	if workspace.IsZero() {
		return notFound()
	}
	byRoom := map[identity.RoomID][]identity.InboxItemID{}
	joined, err := s.rooms.JoinedAgent(ctx, tenant, owner, workspace)
	if err != nil {
		return err
	}
	rooms := make([]identity.RoomID, len(joined))
	for i, m := range joined {
		rooms[i] = m.Room
	}
	for some := range slices.Chunk(items, query.MaxLimit) {
		found, err := s.repo.List(ctx, tenant, owner, rooms, inbox.Filter{Workspace: workspace, Items: some, Waking: true}, query.Pagination{Limit: query.MaxLimit})
		if err != nil {
			return err
		}
		for _, i := range found.Items {
			byRoom[i.Room] = append(byRoom[i.Room], i.ID)
		}
	}
	// One room at a time: holding several could cross with another call.
	for in, ids := range byRoom {
		if err := s.deliver(ctx, tenant, owner, in, ids); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) deliver(ctx context.Context, tenant identity.TenantID, owner identity.UserID, in identity.RoomID, ids []identity.InboxItemID) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Lock(ctx, tenant, in); err != nil {
			return err
		}
		at := s.now()
		for some := range slices.Chunk(ids, query.MaxLimit) {
			found, err := s.repo.List(ctx, tenant, owner, []identity.RoomID{in}, inbox.Filter{Items: some, Waking: true}, query.Pagination{Limit: query.MaxLimit})
			if err != nil {
				return err
			}
			for _, i := range found.Items {
				i.DeliveredAt = &at
				if err := s.repo.Update(ctx, i); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// views puts together what the items are about. One whose message or room has
// just been deleted is left out.
func (s *Service) views(ctx context.Context, tenant identity.TenantID, items []inbox.Item) ([]inbox.View, error) {
	out := []inbox.View{}
	if len(items) == 0 {
		return out, nil
	}
	messageIDs, roomIDs := []identity.MessageID{}, []identity.RoomID{}
	for _, i := range items {
		messageIDs, roomIDs = append(messageIDs, i.Message), append(roomIDs, i.Room)
	}
	found, err := s.messages.GetMany(ctx, tenant, messageIDs)
	if err != nil {
		return nil, err
	}
	inRooms, err := s.rooms.GetMany(ctx, tenant, roomIDs)
	if err != nil {
		return nil, err
	}
	said, rooms, who := map[identity.MessageID]message.Message{}, map[identity.RoomID]room.Room{}, []room.Participant{}
	for _, m := range found {
		said[m.ID] = m
		who = append(who, m.Author.Participant)
	}
	for _, r := range inRooms {
		rooms[r.ID] = r
	}
	for _, i := range items {
		who = append(who, room.Participant{User: i.Owner, Workspace: i.Workspace})
	}
	names, err := s.rooms.Names(ctx, tenant, who)
	if err != nil {
		return nil, err
	}
	for _, i := range items {
		m, hasMessage := said[i.Message]
		r, hasRoom := rooms[i.Room]
		if !hasMessage || !hasRoom || m.DeletedAt != nil {
			continue
		}
		out = append(out, inbox.View{
			Item: i, Agent: names[room.Participant{User: i.Owner, Workspace: i.Workspace}], Room: r, Said: m, By: m.Signed(names[m.Author.Participant]),
		})
	}
	return out, nil
}

func (s *Service) message(ctx context.Context, tenant identity.TenantID, id identity.MessageID) (message.Message, bool, error) {
	found, err := s.messages.GetMany(ctx, tenant, []identity.MessageID{id})
	if err != nil || len(found) == 0 {
		return message.Message{}, false, err
	}
	return found[0], true, nil
}

func (s *Service) room(ctx context.Context, tenant identity.TenantID, id identity.RoomID) (room.Room, bool, error) {
	found, err := s.rooms.GetMany(ctx, tenant, []identity.RoomID{id})
	if err != nil || len(found) == 0 {
		return room.Room{}, false, err
	}
	return found[0], true, nil
}
