package roomsvc

import (
	"context"
	"slices"
	"strings"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// active returns who may own a room, for an administrator who still is in the
// team: everyone in it but the guests.
func (s *Service) active(ctx context.Context, tenant identity.TenantID, admin identity.UserID) ([]identity.UserID, error) {
	users, err := s.team.Active(ctx, tenant)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(users, admin) {
		return nil, errx.Forbidden("you are no longer in the team")
	}
	guests, err := s.guests.Guests(ctx, tenant)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(users), func(u identity.UserID) bool { return slices.Contains(guests, u) }), nil
}

// Ownerless returns the rooms whose owner left the team or became a guest, by
// slug.
func (s *Service) Ownerless(ctx context.Context, tenant identity.TenantID, admin identity.UserID) ([]room.Ownerless, error) {
	active, err := s.active(ctx, tenant, admin)
	if err != nil {
		return nil, err
	}
	owners, err := s.repo.OwnersExcept(ctx, tenant, active)
	if err != nil || len(owners) == 0 {
		return []room.Ownerless{}, err
	}
	ids := make([]identity.RoomID, len(owners))
	for i, m := range owners {
		ids[i] = m.Room
	}
	rooms, err := s.repo.FindMany(ctx, tenant, ids)
	if err != nil {
		return nil, err
	}
	members, err := s.repo.MembersOf(ctx, tenant, ids)
	if err != nil {
		return nil, err
	}
	profiles, err := s.profiles(ctx, tenant, members)
	if err != nil {
		return nil, err
	}
	out := make([]room.Ownerless, len(rooms))
	at := map[identity.RoomID]int{}
	for i, r := range rooms {
		out[i].Room, at[r.ID] = r, i
	}
	for _, p := range profiles {
		i, ok := at[p.Room]
		switch {
		case !ok || p.Kind != room.KindPerson:
		case p.Role == room.RoleOwner:
			out[i].Owner = p
		case slices.Contains(active, p.User):
			out[i].People = append(out[i].People, p)
		}
	}
	slices.SortFunc(out, func(a, b room.Ownerless) int { return strings.Compare(a.Slug, b.Slug) })
	return out, nil
}

// abandoned locks a room and returns it with its owner, who must not be among
// active. Any other room is NotFound: an administrator learns nothing of it.
func (s *Service) abandoned(ctx context.Context, tenant identity.TenantID, id identity.RoomID, active []identity.UserID) (room.Room, room.Member, error) {
	r, err := s.repo.Lock(ctx, tenant, id)
	if err != nil {
		return room.Room{}, room.Member{}, err
	}
	members, err := s.repo.MembersOf(ctx, tenant, []identity.RoomID{id})
	if err != nil {
		return room.Room{}, room.Member{}, err
	}
	i := slices.IndexFunc(members, func(m room.Member) bool { return m.Role == room.RoleOwner })
	if i < 0 || slices.Contains(active, members[i].User) {
		return room.Room{}, room.Member{}, errx.NotFound("channel not found")
	}
	return r, members[i], nil
}

// TransferOwnerless gives an ownerless room to a person in it. The previous
// owner leaves with their agents, unless they are still in the team.
func (s *Service) TransferOwnerless(ctx context.Context, tenant identity.TenantID, admin identity.UserID, id identity.RoomID, to identity.MemberID) error {
	active, err := s.active(ctx, tenant, admin)
	if err != nil {
		return err
	}
	guests, err := s.guests.Guests(ctx, tenant)
	if err != nil {
		return err
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		r, owner, err := s.abandoned(ctx, tenant, id, active)
		if err != nil {
			return err
		}
		next, err := s.repo.FindMember(ctx, tenant, id, to)
		if err != nil {
			return err
		}
		if next.Kind != room.KindPerson || !slices.Contains(active, next.User) {
			return errx.Validation("the new owner must be a person of the channel who is still in the team, and not a guest").WithDetail("field", "member_id")
		}
		if err := s.handOver(ctx, r, owner, next, admin); err != nil {
			return err
		}
		if slices.Contains(guests, owner.User) {
			return s.repo.UpdateRole(ctx, tenant, owner.ID, room.RoleMember)
		}
		owner.Role = room.RoleAdmin
		return s.remove(ctx, r, owner, admin)
	})
}

// DeleteOwnerless deletes an ownerless room.
func (s *Service) DeleteOwnerless(ctx context.Context, tenant identity.TenantID, admin identity.UserID, id identity.RoomID) error {
	active, err := s.active(ctx, tenant, admin)
	if err != nil {
		return err
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		r, _, err := s.abandoned(ctx, tenant, id, active)
		if err != nil {
			return err
		}
		return s.drop(ctx, r, admin)
	})
}
