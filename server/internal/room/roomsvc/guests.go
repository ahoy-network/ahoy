package roomsvc

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// Circle implements room.Queries.
func (s *Service) Circle(ctx context.Context, tenant identity.TenantID, user identity.UserID) (identity.Circle, error) {
	guest, err := s.guests.IsGuest(ctx, tenant, user)
	if err != nil {
		return identity.Circle{}, err
	}
	out := identity.Circle{Everyone: !guest}
	if out.Guests, err = s.guests.Guests(ctx, tenant); err != nil {
		return identity.Circle{}, err
	}
	if len(out.Guests) == 0 && !guest {
		return out, nil
	}
	with, err := s.repo.Companions(ctx, tenant, user)
	if err != nil {
		return identity.Circle{}, err
	}
	out.People = []identity.UserID{user}
	for _, p := range with {
		if p.Workspace.IsZero() {
			out.People = append(out.People, p.User)
		} else {
			out.Agents = append(out.Agents, p.Workspace)
		}
	}
	return out, nil
}

// Roomless implements room.Queries.
func (s *Service) Roomless(ctx context.Context, tenant identity.TenantID, user identity.UserID) (bool, error) {
	in, err := s.repo.InRooms(ctx, tenant, user)
	return err == nil && !in, err
}

// rank is what a role is worth: a guest manages nothing, whatever they were
// before they became one.
func (s *Service) rank(ctx context.Context, tenant identity.TenantID, user identity.UserID, role room.Role) (room.Role, error) {
	if !role.Can(room.ActionManage) {
		return role, nil
	}
	guest, err := s.guests.IsGuest(ctx, tenant, user)
	if err != nil {
		return "", err
	}
	if guest {
		return room.RoleMember, nil
	}
	return role, nil
}

// mayManage refuses to give a guest a role that manages the room.
func (s *Service) mayManage(ctx context.Context, tenant identity.TenantID, user identity.UserID, role room.Role) error {
	got, err := s.rank(ctx, tenant, user, role)
	if err == nil && got != role {
		err = errx.Business("a guest of the server cannot manage a channel").WithDetail("field", "role")
	}
	return err
}

// view is a room as user sees it: a guest only sees the ones they are in.
func (s *Service) view(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID) (room.View, error) {
	v, err := s.repo.View(ctx, tenant, user, id)
	if err != nil {
		return room.View{}, err
	}
	if v.Role == "" {
		guest, err := s.guests.IsGuest(ctx, tenant, user)
		if err != nil {
			return room.View{}, err
		}
		if guest {
			return room.View{}, errx.NotFound("room not found")
		}
	}
	v.Role, err = s.rank(ctx, tenant, user, v.Role)
	return v, err
}

// outside turns "member not found" into what user, who is not in r, may know.
func (s *Service) outside(ctx context.Context, r room.Room, user identity.UserID, err error) error {
	if !isNotFound(err) {
		return err
	}
	hidden := r.Visibility == room.VisibilityPrivate
	if !hidden {
		if hidden, err = s.guests.IsGuest(ctx, r.Tenant, user); err != nil {
			return err
		}
	}
	if hidden {
		return errx.NotFound("conversation not found")
	}
	return errx.Forbidden("you are not a member of this channel")
}
