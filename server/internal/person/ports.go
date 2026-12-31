package person

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
)

// Commands change the directory.
type Commands interface {
	// RecordSignIn adds the person on their first sign-in and refreshes their
	// name and email on later ones. Safe to repeat, and to run out of order.
	RecordSignIn(ctx context.Context, input SignIn) error
	// ChangeHandle renames the caller. A handle in use is a Conflict.
	ChangeHandle(ctx context.Context, tenant identity.TenantID, user identity.UserID, input ChangeHandle) (Person, error)
	// ChangeProfile replaces what the caller says of themselves. A name they
	// write is theirs: signing in no longer refreshes it.
	ChangeProfile(ctx context.Context, tenant identity.TenantID, user identity.UserID, input Profile) (Person, error)
	// Here records that they have Ahoy in front of them, and reports whether
	// others now see them arrive. It is said again while it lasts. Whoever hides
	// it, or has no profile yet, changes nothing.
	Here(ctx context.Context, tenant identity.TenantID, user identity.UserID) (arrived bool, err error)
	// HidePresence says whether others see when the caller is here, and with that
	// whether the caller sees it of others. Hiding also forgets when they were.
	HidePresence(ctx context.Context, tenant identity.TenantID, user identity.UserID, hide bool) (Person, error)
	// SetAway records whether someone left the team. Whoever has no profile yet
	// changes nothing.
	SetAway(ctx context.Context, tenant identity.TenantID, user identity.UserID, away bool) error
}

// Queries read the directory.
type Queries interface {
	// Get also returns whoever left, like GetMany.
	Get(ctx context.Context, tenant identity.TenantID, user identity.UserID) (Person, error)
	// GetByHandle is NotFound for whoever left, whose handle stays theirs.
	GetByHandle(ctx context.Context, tenant identity.TenantID, handle string) (Person, error)
	// GetMany returns the known ones among users, in no particular order.
	GetMany(ctx context.Context, tenant identity.TenantID, users []identity.UserID) ([]Person, error)
	// List returns who is in the team and in circle, by handle.
	List(ctx context.Context, tenant identity.TenantID, circle identity.Circle, page query.Pagination) (query.Paginated[Person], error)
}

// Repository persists people. Another tenant's person is NotFound.
type Repository interface {
	// Create reports false, without failing the surrounding transaction, when
	// the person already exists, or someone or a bot has the handle.
	Create(ctx context.Context, p Person) (created bool, err error)
	Find(ctx context.Context, tenant identity.TenantID, user identity.UserID) (Person, error)
	// Lock is Find, holding the person until the transaction ends.
	Lock(ctx context.Context, tenant identity.TenantID, user identity.UserID) (Person, error)
	// FindByHandle and List leave out whoever is away.
	FindByHandle(ctx context.Context, tenant identity.TenantID, handle string) (Person, error)
	// FindMany skips the ones it does not have.
	FindMany(ctx context.Context, tenant identity.TenantID, users []identity.UserID) ([]Person, error)
	List(ctx context.Context, tenant identity.TenantID, circle identity.Circle, page query.Pagination) (query.Paginated[Person], error)
	// Refresh stores organization, name, email and last sign-in, unless a later
	// sign-in was already stored. It leaves a name the person chose, and never
	// touches the handle or the rest of the profile.
	Refresh(ctx context.Context, p Person) error
	// UpdateProfile stores the profile and whether the name was chosen.
	UpdateProfile(ctx context.Context, p Person) error
	// UpdatePresence stores when they were here and whether they hide it.
	UpdatePresence(ctx context.Context, p Person) error
	SetAway(ctx context.Context, tenant identity.TenantID, user identity.UserID, away bool) error
	// UpdateHandle returns Conflict when someone or a bot in the tenant has it.
	UpdateHandle(ctx context.Context, tenant identity.TenantID, user identity.UserID, handle string) error
}
