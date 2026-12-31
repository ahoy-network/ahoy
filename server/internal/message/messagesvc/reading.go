package messagesvc

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// MarkRead records how far user has read.
func (s *Service) MarkRead(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, input message.Read) error {
	if err := input.Validate(); err != nil {
		return err
	}
	access, err := s.rooms.Access(ctx, tenant, room.Participant{User: user}, in)
	if err != nil {
		return err
	}
	if !input.Thread.IsZero() {
		root, err := s.repo.Find(ctx, tenant, in, input.Thread)
		if err != nil {
			return err
		}
		if !root.Thread.IsZero() {
			return errx.Validation("a thread is named by the message that started it").WithDetail("field", "thread_id")
		}
		if access.Room.BetweenAgents() {
			input.Thread = identity.MessageID{}
		}
	}
	return s.repo.MarkRead(ctx, tenant, in, user, input)
}

// ReadActivity records that user has seen every thread and mention.
func (s *Service) ReadActivity(ctx context.Context, tenant identity.TenantID, user identity.UserID) error {
	joined, err := s.rooms.Joined(ctx, tenant, user)
	if err != nil {
		return err
	}
	ids := make([]identity.RoomID, len(joined))
	for i, m := range joined {
		ids[i] = m.Room
	}
	return s.repo.MarkActivityRead(ctx, tenant, ids, user)
}

// HasRead reports whether user has read m.
func (s *Service) HasRead(ctx context.Context, user identity.UserID, m message.Message) (bool, error) {
	thread := m.Thread
	if !thread.IsZero() {
		rooms, err := s.rooms.GetMany(ctx, m.Tenant, []identity.RoomID{m.Room})
		if err != nil {
			return false, err
		}
		if len(rooms) > 0 && rooms[0].BetweenAgents() {
			thread = identity.MessageID{}
		}
	}
	seq, err := s.repo.ReadUpTo(ctx, m.Tenant, m.Room, user, thread)
	return err == nil && seq >= m.Seq, err
}

// Unread returns the rooms where user has something to read.
func (s *Service) Unread(ctx context.Context, tenant identity.TenantID, user identity.UserID) ([]message.Unread, error) {
	in, err := s.memberships(ctx, tenant, user)
	if err != nil {
		return nil, err
	}
	return s.repo.Unread(ctx, tenant, user, in)
}

// Latest returns the last thing said in each direct message of user.
func (s *Service) Latest(ctx context.Context, tenant identity.TenantID, user identity.UserID) ([]message.Reply, error) {
	joined, err := s.memberships(ctx, tenant, user)
	if err != nil {
		return nil, err
	}
	var in []identity.RoomID
	for _, m := range joined {
		if m.Direct && !m.OnlyPeople {
			in = append(in, m.Room)
		}
	}
	found, err := s.repo.Latest(ctx, tenant, in)
	if err != nil {
		return nil, err
	}
	who := make([]room.Participant, len(found))
	for i, m := range found {
		who[i] = m.Author.Participant
	}
	names, err := s.rooms.Names(ctx, tenant, who)
	if err != nil {
		return nil, err
	}
	out := make([]message.Reply, len(found))
	for i, m := range found {
		out[i] = message.Reply{Message: m, By: m.Signed(names[m.Author.Participant])}
	}
	return out, nil
}

// Activity returns the threads of user and what calls them.
func (s *Service) Activity(ctx context.Context, tenant identity.TenantID, user identity.UserID, kind message.ActivityKind, page query.Pagination) (message.ActivityPage, error) {
	out := message.ActivityPage{Items: []message.ActivityView{}}
	joined, err := s.memberships(ctx, tenant, user)
	if err != nil {
		return out, err
	}
	var in []message.Membership
	for _, m := range joined {
		if !m.OnlyPeople {
			in = append(in, m)
		}
	}
	found, more, err := s.repo.Activity(ctx, tenant, user, in, kind, page.Normalize())
	if err != nil {
		return out, err
	}
	byRoom := map[identity.RoomID][]message.Message{}
	for _, a := range found {
		byRoom[a.Message.Room] = append(byRoom[a.Message.Room], a.Message)
	}
	views := map[identity.MessageID]message.View{}
	for id, said := range byRoom {
		access, err := s.rooms.Access(ctx, tenant, room.Participant{User: user}, id)
		if isNotFound(err) { // they left meanwhile
			continue
		}
		if err != nil {
			return out, err
		}
		shown, err := s.views(ctx, access, said)
		if err != nil {
			return out, err
		}
		for _, v := range shown {
			views[v.ID] = v
		}
	}
	for _, a := range found {
		if v, ok := views[a.Message.ID]; ok {
			unread := a.Unread || a.Kind == message.ActivityThread && v.Talk != nil && v.Talk.Unread > 0
			out.Items = append(out.Items, message.ActivityView{Kind: a.Kind, View: v, Unread: unread})
		}
	}
	out.More = more
	return out, nil
}

func (s *Service) memberships(ctx context.Context, tenant identity.TenantID, user identity.UserID) ([]message.Membership, error) {
	joined, err := s.rooms.Joined(ctx, tenant, user)
	if err != nil {
		return nil, err
	}
	ids, out := make([]identity.RoomID, len(joined)), make([]message.Membership, len(joined))
	for i, m := range joined {
		ids[i] = m.Room
	}
	rooms, err := s.rooms.GetMany(ctx, tenant, ids)
	if err != nil {
		return nil, err
	}
	known := map[identity.RoomID]room.Room{}
	for _, r := range rooms {
		known[r.ID] = r
	}
	for i, m := range joined {
		out[i] = membershipOf(known[m.Room], m)
	}
	return out, nil
}

func membershipOf(r room.Room, m room.Member) message.Membership {
	return message.Membership{Room: m.Room, Since: m.JoinedAt, OnlyPeople: r.BetweenAgents(), Direct: r.Kind == room.KindDM}
}

// talks sums up the threads that begin in found. An agent reads the messages
// and has no use for it.
func (s *Service) talks(ctx context.Context, access room.Access, found []message.Message) (map[identity.MessageID]*message.Talk, error) {
	var roots []identity.MessageID
	for _, m := range found {
		if m.Replies > 0 {
			roots = append(roots, m.ID)
		}
	}
	reader := access.Member.Participant()
	if len(roots) == 0 || !reader.Workspace.IsZero() {
		return nil, nil
	}
	tenant := access.Room.Tenant
	sums, err := s.repo.SumUp(ctx, tenant, reader.User, []message.Membership{membershipOf(access.Room, access.Member)}, roots)
	if err != nil {
		return nil, err
	}
	var ids []identity.MessageID
	for _, t := range sums {
		ids = append(ids, t.Last...)
	}
	last, err := s.repo.FindMany(ctx, tenant, ids)
	if err != nil {
		return nil, err
	}
	said, who := map[identity.MessageID]message.Message{}, make([]room.Participant, len(last))
	for i, m := range last {
		said[m.ID], who[i] = m, m.Author.Participant
	}
	names, err := s.rooms.Names(ctx, tenant, who)
	if err != nil {
		return nil, err
	}
	out := map[identity.MessageID]*message.Talk{}
	for _, t := range sums {
		talk := &message.Talk{Unread: t.Unread}
		for _, id := range t.Last {
			if m, ok := said[id]; ok && m.DeletedAt == nil {
				talk.Authors = append(talk.Authors, message.Reply{Message: m, By: m.Signed(names[m.Author.Participant])})
			}
		}
		if len(talk.Authors) > 0 {
			out[t.Root] = talk
		}
	}
	return out, nil
}
