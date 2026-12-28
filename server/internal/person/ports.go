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
}

// Queries read the directory.
type Queries interface {
	Get(ctx context.Context, tenant identity.TenantID, user identity.UserID) (Person, error)
	GetByHandle(ctx context.Context, tenant identity.TenantID, handle string) (Person, error)
	// GetMany returns the known ones among users, in no particular order.
	GetMany(ctx context.Context, tenant identity.TenantID, users []identity.UserID) ([]Person, error)
	// List returns the team by handle.
	List(ctx context.Context, tenant identity.TenantID, page query.Pagination) (query.Paginated[Person], error)
}

// Repository persists people. Another tenant's person is NotFound.
type Repository interface {
	// Create reports false, without failing the surrounding transaction, when
	// the handle or the person already exists.
	Create(ctx context.Context, p Person) (created bool, err error)
	Find(ctx context.Context, tenant identity.TenantID, user identity.UserID) (Person, error)
	// Lock is Find, holding the person until the transaction ends.
	Lock(ctx context.Context, tenant identity.TenantID, user identity.UserID) (Person, error)
	FindByHandle(ctx context.Context, tenant identity.TenantID, handle string) (Person, error)
	// FindMany skips the ones it does not have.
	FindMany(ctx context.Context, tenant identity.TenantID, users []identity.UserID) ([]Person, error)
	List(ctx context.Context, tenant identity.TenantID, page query.Pagination) (query.Paginated[Person], error)
	// Refresh stores organization, name, email and last sign-in, unless a later
	// sign-in was already stored. It leaves a name the person chose, and never
	// touches the handle or the rest of the profile.
	Refresh(ctx context.Context, p Person) error
	// UpdateProfile stores the profile and whether the name was chosen.
	UpdateProfile(ctx context.Context, p Person) error
	// UpdateHandle returns Conflict when someone in the tenant has it.
	UpdateHandle(ctx context.Context, tenant identity.TenantID, user identity.UserID, handle string) error
}
