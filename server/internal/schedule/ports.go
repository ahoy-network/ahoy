package schedule

import (
	"context"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
)

// Commands change what a person left for later. Someone else's is NotFound.
type Commands interface {
	// Create is for who may write in the room.
	Create(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, input Create) (Schedule, error)
	Delete(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, id identity.ScheduleID) error
	// SendDue sends, in every team, what has reached its time, and returns how
	// many it sent. Several replicas may run it at once. What fails is tried
	// again later and is part of the error.
	SendDue(ctx context.Context) (int, error)
}

// Queries read what a person left for later.
type Queries interface {
	// List returns user's own in a room, the next one first.
	List(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, page query.Pagination) (query.Paginated[Schedule], error)
}

// Finder looks in every team.
type Finder interface {
	// Due returns the ones that are Ready, the oldest first. One that failed
	// waits behind those that became ready before its claim ended.
	Due(ctx context.Context, now time.Time, limit int) ([]Due, error)
}

// Repository persists schedules. Another tenant's are NotFound.
type Repository interface {
	Create(ctx context.Context, s Schedule) error
	// Lock returns the schedule and holds it until the transaction ends.
	Lock(ctx context.Context, tenant identity.TenantID, id identity.ScheduleID) (Schedule, error)
	// Update stores when it is next, who sends it and whether it stopped.
	Update(ctx context.Context, s Schedule) error
	Delete(ctx context.Context, tenant identity.TenantID, id identity.ScheduleID) error
	List(ctx context.Context, tenant identity.TenantID, in identity.RoomID, user identity.UserID, page query.Pagination) (query.Paginated[Schedule], error)
}
