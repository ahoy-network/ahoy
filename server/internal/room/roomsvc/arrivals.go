package roomsvc

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// SetDefault implements room.Commands.
func (s *Service) SetDefault(ctx context.Context, tenant identity.TenantID, admin identity.UserID, id identity.RoomID, on bool) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		r, err := s.repo.Lock(ctx, tenant, id)
		if err != nil {
			return err
		}
		if r.Kind != room.KindRoom || r.Visibility == room.VisibilityPrivate {
			return errx.NotFound("conversation not found")
		}
		if r.Default == on {
			return nil
		}
		r.Default, r.UpdatedAt = on, s.now()
		if err := s.repo.Update(ctx, r); err != nil {
			return err
		}
		return s.events.Publish(ctx, room.NewUpdated(r, admin, []string{"default"}))
	})
}

// Found implements room.Commands.
func (s *Service) Found(ctx context.Context, tenant identity.TenantID, owner identity.UserID) error {
	r := room.New(tenant, room.Settings{
		Slug: "general", Name: "General", Visibility: room.VisibilityTeam, JoinPolicy: room.JoinOpen,
	}, s.now())
	r.Default = true
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if empty, err := s.repo.Empty(ctx, tenant); err != nil || !empty {
			return err
		}
		if err := s.repo.Create(ctx, r); err != nil {
			return err
		}
		if err := s.repo.AddMember(ctx, s.person(r, owner, tenant, room.RoleOwner, owner)); err != nil {
			return err
		}
		return s.events.Publish(ctx, room.NewCreated(r, owner))
	})
}

// Welcome implements room.Commands.
func (s *Service) Welcome(ctx context.Context, tenant identity.TenantID, user identity.UserID) error {
	if guest, err := s.guests.IsGuest(ctx, tenant, user); err != nil || guest {
		return err
	}
	rooms, err := s.repo.Defaults(ctx, tenant)
	if err != nil {
		return err
	}
	for _, r := range rooms {
		err := s.usher(ctx, tenant, r.ID, user, user, func(_ context.Context, r room.Room) (bool, error) { return r.Default, nil })
		if err != nil {
			return err
		}
	}
	return nil
}

// Bring implements room.Commands.
func (s *Service) Bring(ctx context.Context, tenant identity.TenantID, inviter, user identity.UserID, rooms []identity.RoomID) error {
	for _, id := range rooms {
		err := s.usher(ctx, tenant, id, inviter, user, func(ctx context.Context, r room.Room) (bool, error) {
			if r.JoinPolicy == room.JoinOpen {
				return true, nil
			}
			m, err := s.repo.FindPerson(ctx, tenant, r.ID, inviter)
			if isNotFound(err) {
				return false, nil
			}
			if err != nil {
				return false, err
			}
			role, err := s.rank(ctx, tenant, inviter, m.Role)
			return r.Can(role, room.ActionManage), err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// usher adds user to a room that still takes them, as it is under its lock.
func (s *Service) usher(ctx context.Context, tenant identity.TenantID, id identity.RoomID, by, user identity.UserID, takes func(context.Context, room.Room) (bool, error)) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		r, err := s.repo.Lock(ctx, tenant, id)
		if isNotFound(err) || (err == nil && r.Kind != room.KindRoom) {
			return nil
		}
		if err != nil {
			return err
		}
		if ok, err := takes(ctx, r); err != nil || !ok {
			return err
		}
		if _, err := s.repo.FindPerson(ctx, tenant, id, user); err == nil || !isNotFound(err) {
			return err
		}
		m := s.person(r, user, tenant, room.RoleMember, by)
		if err := s.repo.AddMember(ctx, m); err != nil {
			return err
		}
		return s.events.Publish(ctx, room.NewMemberAdded(r, m))
	})
}
