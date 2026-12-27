package room

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
)

// Commands change rooms on behalf of user. A room user cannot see is NotFound;
// one they see but may not change is Forbidden.
type Commands interface {
	// Create makes user the owner.
	Create(ctx context.Context, tenant identity.TenantID, user identity.UserID, input Settings) (View, error)
	Update(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, input Update) (View, error)
	Delete(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID) error
	// Transfer makes another person of the room its owner; user stays as admin.
	Transfer(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, to identity.MemberID) (View, error)

	// Join enters an open room. It is a no-op for a member.
	Join(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID) (View, error)
	// Leave takes user's agents along. The owner must transfer the room first.
	Leave(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID) error

	AddPerson(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, input AddPerson) (Profile, error)
	// AddAgent brings one of user's own agents.
	AddAgent(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, input AddAgent) (Profile, error)
	ChangeRole(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, member identity.MemberID, input ChangeRole) (Profile, error)
	// RemoveMember removes a person with their agents, or one agent. Anyone may
	// remove their own agents.
	RemoveMember(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, member identity.MemberID) error
}

// Queries read rooms as user sees them: the ones they are in and the ones
// visible to the team.
type Queries interface {
	Get(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID) (View, error)
	// List returns rooms by slug.
	List(ctx context.Context, tenant identity.TenantID, user identity.UserID, filter Filter, page query.Pagination) (query.Paginated[View], error)
	// Members returns people first, then agents, each by role.
	Members(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, page query.Pagination) (query.Paginated[Profile], error)
}

// Repository persists rooms and their members. Another tenant's are NotFound.
type Repository interface {
	// Create returns Conflict when the slug is taken. Update does too.
	Create(ctx context.Context, r Room) error
	Update(ctx context.Context, r Room) error
	// Delete removes the room and its members.
	Delete(ctx context.Context, tenant identity.TenantID, id identity.RoomID) error
	// Lock returns the room and holds it until the transaction ends. Every
	// change takes it first, so what was checked still holds when writing.
	Lock(ctx context.Context, tenant identity.TenantID, id identity.RoomID) (Room, error)
	// View returns NotFound for a room viewer cannot see.
	View(ctx context.Context, tenant identity.TenantID, viewer identity.UserID, id identity.RoomID) (View, error)
	List(ctx context.Context, tenant identity.TenantID, viewer identity.UserID, filter Filter, page query.Pagination) (query.Paginated[View], error)

	// AddMember returns Conflict when the person or agent is already in.
	AddMember(ctx context.Context, m Member) error
	FindMember(ctx context.Context, tenant identity.TenantID, room identity.RoomID, id identity.MemberID) (Member, error)
	FindPerson(ctx context.Context, tenant identity.TenantID, room identity.RoomID, user identity.UserID) (Member, error)
	AgentsOf(ctx context.Context, tenant identity.TenantID, room identity.RoomID, owner identity.UserID) ([]Member, error)
	Members(ctx context.Context, tenant identity.TenantID, room identity.RoomID, page query.Pagination) (query.Paginated[Member], error)
	// UpdateRole returns Conflict for a second owner.
	UpdateRole(ctx context.Context, tenant identity.TenantID, id identity.MemberID, role Role) error
	RemoveMember(ctx context.Context, tenant identity.TenantID, id identity.MemberID) error
}
