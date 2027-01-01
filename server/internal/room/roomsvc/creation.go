package roomsvc

import (
	"context"
	"slices"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// Creation implements room.Queries. Whoever left the team, or is a guest now,
// is not told.
func (s *Service) Creation(ctx context.Context, tenant identity.TenantID, admin identity.UserID) (room.Creation, error) {
	c, err := s.repo.Creation(ctx, tenant)
	if err != nil || len(c.People) == 0 {
		return c, err
	}
	active, err := s.active(ctx, tenant, admin)
	if err != nil {
		return room.Creation{}, err
	}
	c.People = slices.DeleteFunc(slices.Clone(c.People), func(u identity.UserID) bool { return !slices.Contains(active, u) })
	return c, nil
}

// SetCreation implements room.Commands.
func (s *Service) SetCreation(ctx context.Context, tenant identity.TenantID, admin identity.UserID, input room.Creation) (room.Creation, error) {
	if err := input.Validate(); err != nil {
		return room.Creation{}, err
	}
	active, err := s.active(ctx, tenant, admin)
	if err != nil {
		return room.Creation{}, err
	}
	people := []identity.UserID{}
	for _, u := range input.People {
		if !slices.Contains(active, u) {
			return room.Creation{}, errx.Validation("everyone chosen must be a member of the server").WithDetail("field", "people")
		}
		if !slices.Contains(people, u) {
			people = append(people, u)
		}
	}
	input.People = people
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.SaveCreation(ctx, tenant, input); err != nil {
			return err
		}
		return s.events.Publish(ctx, room.NewCreationChanged(tenant, admin, input, s.now()))
	})
	return input, err
}

// MayCreate implements room.Queries.
func (s *Service) MayCreate(ctx context.Context, tenant identity.TenantID, user identity.UserID) (bool, error) {
	if guest, err := s.guests.IsGuest(ctx, tenant, user); err != nil || guest {
		return false, err
	}
	c, err := s.repo.Creation(ctx, tenant)
	if err != nil || c.Allows(user, false) {
		return err == nil, err
	}
	// Who administers the team is asked only when it decides.
	standing, err := s.team.Standing(ctx, tenant, user)
	return err == nil && c.Allows(user, standing.Has(permission.AdminAccess)), err
}
