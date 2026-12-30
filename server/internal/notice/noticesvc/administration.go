package noticesvc

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// Everywhere returns every source of the team.
func (s *Service) Everywhere(ctx context.Context, tenant identity.TenantID, admin identity.UserID, page query.Pagination) (query.Paginated[notice.Placed], error) {
	out := query.Paginated[notice.Placed]{Items: []notice.Placed{}}
	found, err := s.repo.ListAll(ctx, tenant, page)
	if err != nil {
		return out, err
	}
	out.Page = found.Page
	views, err := s.views(ctx, tenant, found.Items)
	if err != nil {
		return out, err
	}
	places := map[identity.RoomID]notice.Placed{}
	for _, v := range views {
		at, known := places[v.Room]
		if !known {
			if at, err = s.place(ctx, tenant, admin, v.Room); err != nil {
				return out, err
			}
			places[v.Room] = at
		}
		if at.Place == nil {
			out.Items = append(out.Items, v.Hidden())
			continue
		}
		at.View = v
		out.Items = append(out.Items, at)
	}
	return out, nil
}

// place returns a room as admin sees it: without it, when they do not.
func (s *Service) place(ctx context.Context, tenant identity.TenantID, admin identity.UserID, in identity.RoomID) (notice.Placed, error) {
	access, err := s.rooms.Access(ctx, tenant, room.Participant{User: admin}, in)
	if err == nil {
		return notice.Placed{Place: &access.Room, Manages: access.Can(room.ActionManage)}, nil
	}
	if isType(err, errx.TypeNotFound) {
		return notice.Placed{}, nil
	}
	if !isType(err, errx.TypeAuthorization) {
		return notice.Placed{}, err
	}
	// One that anyone may find, and they are not in.
	found, err := s.rooms.GetMany(ctx, tenant, []identity.RoomID{in})
	if err != nil || len(found) == 0 {
		return notice.Placed{}, err
	}
	return notice.Placed{Place: &found[0]}, nil
}

// MoveTo takes a source to another room.
func (s *Service) MoveTo(ctx context.Context, tenant identity.TenantID, admin identity.UserID, id identity.NoticeSourceID, to identity.RoomID) error {
	if err := s.manages(ctx, tenant, admin, to); err != nil {
		return err
	}
	source, err := s.repo.Find(ctx, tenant, id)
	if err != nil || source.Room == to {
		return err
	}
	at, err := s.place(ctx, tenant, admin, source.Room)
	if err != nil {
		return err
	}
	if at.Place == nil {
		return errx.Forbidden("it is in a private channel that you are not in, and what it brings is for that channel; you may only remove it")
	}
	if err := s.giveUp(ctx, tenant, id); err != nil {
		return err
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		source, err := s.repo.Lock(ctx, tenant, source.Room, id)
		if err != nil {
			return err
		}
		from := source.Room
		source.Room, source.CreatedBy = to, admin
		if err := s.repo.Relocate(ctx, source); err != nil {
			return err
		}
		return s.events.Publish(ctx, notice.NewSourceMoved(source, from, s.now()))
	})
}

// TakeOut closes the address of any source.
func (s *Service) TakeOut(ctx context.Context, tenant identity.TenantID, admin identity.UserID, id identity.NoticeSourceID) error {
	source, err := s.repo.Find(ctx, tenant, id)
	if err != nil {
		return err
	}
	return s.remove(ctx, tenant, admin, source.Room, id)
}

// giveUp says that what a source has not sent will never go.
func (s *Service) giveUp(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID) error {
	waiting, err := s.repo.Waiting(ctx, tenant, id)
	if err != nil {
		return err
	}
	for _, x := range waiting {
		if err := s.delivered(ctx, tenant, x.Message, message.Delivered{State: message.DeliveryFailed, Error: unconnected}); err != nil {
			return err
		}
		if err := s.repo.Settle(ctx, tenant, id, x.Message); err != nil {
			return err
		}
	}
	return nil
}

// delivered tells a message what became of it, in the room where it is: its
// source may have moved to another.
func (s *Service) delivered(ctx context.Context, tenant identity.TenantID, id identity.MessageID, input message.Delivered) error {
	found, err := s.said.GetMany(ctx, tenant, []identity.MessageID{id})
	if err != nil || len(found) == 0 {
		return err
	}
	return s.messages.Delivered(ctx, tenant, found[0].Room, id, input)
}
