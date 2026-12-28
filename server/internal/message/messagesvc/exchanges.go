package messagesvc

import (
	"context"
	"slices"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// Exchanges returns what agents said to each other in the conversations user
// is in.
func (s *Service) Exchanges(ctx context.Context, tenant identity.TenantID, user identity.UserID, with message.ExchangesWith, page query.Pagination) (message.Exchanges, error) {
	out := message.Exchanges{Items: []message.ExchangeView{}}
	if err := with.Validate(); err != nil {
		return out, err
	}
	rooms, err := s.agentRooms(ctx, tenant, user, with)
	if err != nil || len(rooms) == 0 {
		return out, err
	}
	ids := make([]identity.RoomID, 0, len(rooms))
	for id := range rooms {
		ids = append(ids, id)
	}
	found, more, err := s.repo.Exchanges(ctx, tenant, user, ids, page.Normalize())
	if err != nil {
		return out, err
	}
	var who []room.Participant
	to := make([][]room.Participant, len(found))
	for i, x := range found {
		to[i] = slices.DeleteFunc(rooms[x.Room].AgentsIn(), func(p room.Participant) bool { return p.Workspace == x.From.Workspace })
		who = append(append(who, x.From), to[i]...)
	}
	names, err := s.rooms.Names(ctx, tenant, who)
	if err != nil {
		return out, err
	}
	for i, x := range found {
		v := message.ExchangeView{Exchange: x, Asker: message.Party{Participant: x.From, Named: names[x.From]}, To: []message.Party{}}
		for _, p := range to[i] {
			v.To = append(v.To, message.Party{Participant: p, Named: names[p]})
		}
		out.Items = append(out.Items, v)
	}
	out.More = more
	return out, nil
}

// agentRooms returns user's conversations between two agents that with chooses.
func (s *Service) agentRooms(ctx context.Context, tenant identity.TenantID, user identity.UserID, with message.ExchangesWith) (map[identity.RoomID]room.View, error) {
	joined := true
	out := map[identity.RoomID]room.View{}
	for page := (query.Pagination{Limit: query.MaxLimit}); ; page.Offset += page.Limit {
		found, err := s.rooms.List(ctx, tenant, user, room.Filter{Kind: room.KindDM, Joined: &joined}, page)
		if err != nil {
			return nil, err
		}
		for _, v := range found.Items {
			if v.BetweenAgents() && with.Includes(v) {
				out[v.ID] = v
			}
		}
		if len(found.Items) < page.Limit {
			return out, nil
		}
	}
}

// answering is the message that one of an agent to another, sent without a
// thread, goes on from: the last question. With follow, always; without it,
// only when someone else asked it and who has not answered.
func (s *Service) answering(ctx context.Context, stream message.Stream, who room.Participant, follow bool) (identity.MessageID, error) {
	var none identity.MessageID
	last, _, err := s.repo.List(ctx, stream.Tenant, stream.Room, message.Range{Limit: 1})
	if err != nil || len(last) == 0 {
		return none, err
	}
	root := last[0]
	if root.Seq <= stream.ThreadsAfter || root.DeletedAt != nil {
		return none, nil
	}
	if follow {
		return root.ID, nil
	}
	if root.Author.Participant == who {
		return none, nil
	}
	replies, _, err := s.repo.List(ctx, stream.Tenant, stream.Room, message.Range{Thread: root.ID, Limit: query.MaxLimit})
	if err != nil || slices.ContainsFunc(replies, func(m message.Message) bool { return m.Author.Participant == who }) {
		return none, err
	}
	return root.ID, nil
}
