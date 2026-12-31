package messagesvc

import (
	"context"
	"slices"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// Answering returns the message that input, of an agent, would answer.
func (s *Service) Answering(ctx context.Context, tenant identity.TenantID, agent room.Participant, in identity.RoomID, input message.Post) (message.Answer, bool, error) {
	var none message.Answer
	if err := input.Validate(); err != nil {
		return none, false, err
	}
	access, err := s.rooms.Access(ctx, tenant, agent, in)
	if err != nil {
		return none, false, err
	}
	if !access.Can(room.ActionPost) {
		return none, false, errx.Forbidden("your role in this conversation does not allow writing")
	}
	if input.ClientKey != "" {
		if _, err := s.repo.FindByKey(ctx, tenant, in, agent, input.ClientKey); err == nil || !isNotFound(err) {
			return message.Answer{Said: err == nil}, false, err
		}
	}
	thread, between := input.Thread, access.Room.BetweenAgents()
	stream, err := s.repo.Stream(ctx, tenant, in)
	if err != nil {
		return none, false, err
	}
	if thread.IsZero() && between {
		if thread, err = s.answering(ctx, stream, agent, !input.ToSomeone); err != nil {
			return none, false, err
		}
	}
	var said []message.Message
	switch {
	case !thread.IsZero():
		said, err = s.threadOf(ctx, tenant, in, thread)
	case access.Room.Kind == room.KindRoom:
		said, err = s.toAgent(ctx, stream, access)
	case between && input.ToSomeone:
		return none, false, nil // it starts a question
	default:
		said, _, err = s.repo.List(ctx, tenant, in, message.Range{Limit: query.MaxLimit})
		if between {
			said = slices.DeleteFunc(said, func(m message.Message) bool { return m.Seq > stream.ThreadsAfter })
		}
	}
	if err != nil {
		return none, false, err
	}
	for _, m := range slices.Backward(said) {
		if m.DeletedAt == nil && (m.Author.User != agent.User || m.Notice()) {
			return message.Answer{To: m, Thread: thread}, true, nil
		}
	}
	return message.Answer{Thread: thread}, false, nil
}

// threadOf returns a message and its last replies.
func (s *Service) threadOf(ctx context.Context, tenant identity.TenantID, in identity.RoomID, id identity.MessageID) ([]message.Message, error) {
	root, err := s.repo.Find(ctx, tenant, in, id)
	if err != nil {
		return nil, err
	}
	if !root.Thread.IsZero() {
		return nil, errx.Validation("reply to the message that started the thread").WithDetail("field", "thread_id")
	}
	replies, _, err := s.repo.List(ctx, tenant, in, message.Range{Thread: id, Limit: query.MaxLimit})
	return append([]message.Message{root}, replies...), err
}

// toAgent returns what was lately said to an agent in a room, in a thread or
// not, that it has not answered.
func (s *Service) toAgent(ctx context.Context, stream message.Stream, access room.Access) ([]message.Message, error) {
	lately, _, err := s.repo.Changes(ctx, stream.Tenant, stream.Room, max(0, stream.Rev-query.MaxLimit), query.MaxLimit)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(lately, func(a, b message.Message) int { return int(a.Seq - b.Seq) })
	agent, mine, byID := access.Member.Participant(), map[identity.MessageID]bool{}, map[identity.MessageID]message.Message{}
	for _, m := range lately {
		byID[m.ID] = m
		mine[m.ID] = m.Author.Participant == agent
	}
	inThread, err := s.threadsOfBot(ctx, agent, stream.Tenant, lately)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(lately), func(m message.Message) bool {
		if (access.Room.WakeMode != room.WakeAlways || m.Notice()) && !mine[m.Thread] && !m.Reaches(access.Member, byID[m.Thread]) &&
			(!m.GoesOn() || !inThread[m.Thread]) &&
			!slices.ContainsFunc(m.Mentions, func(x message.Mention) bool { return x.Participant == agent }) {
			return true
		}
		return slices.ContainsFunc(lately, func(o message.Message) bool {
			return mine[o.ID] && o.Seq > m.Seq && (o.Thread.IsZero() || o.Thread == m.Thread || o.Thread == m.ID)
		})
	}), nil
}

// threadsOfBot returns the threads of those messages, from the oldest, where
// agent takes part and goes on without a mention; none when it is not a bot.
func (s *Service) threadsOfBot(ctx context.Context, agent room.Participant, tenant identity.TenantID, said []message.Message) (map[identity.MessageID]bool, error) {
	names, err := s.rooms.Names(ctx, tenant, []room.Participant{agent})
	if err != nil || !names[agent].Bot {
		return nil, err
	}
	in, seen := map[identity.MessageID]bool{}, map[identity.MessageID]bool{}
	for _, m := range slices.Backward(said) {
		if !m.GoesOn() || seen[m.Thread] {
			continue
		}
		seen[m.Thread] = true
		took, err := s.repo.TookPart(ctx, m, []identity.WorkspaceID{agent.Workspace})
		if err != nil {
			return nil, err
		}
		in[m.Thread] = len(took) > 0
	}
	return in, nil
}
