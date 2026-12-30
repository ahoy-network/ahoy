package machine

import (
	"context"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
)

// Commands change where a person is signed in, which is the same in every team
// of theirs. Someone else's machine is NotFound.
type Commands interface {
	// SignIn returns the secret, which cannot be read again. The caller has
	// already checked who the person is. The tenant is the one they signed in to.
	SignIn(ctx context.Context, tenant identity.TenantID, user identity.UserID, input SignIn) (Issued, error)
	// Revoke signs the person out of the machine. Repeating it changes nothing.
	Revoke(ctx context.Context, user identity.UserID, id identity.MachineID) (Machine, error)
	// Limit makes the machine serve one team and no other, or every team of the
	// person again when only is zero. The caller has checked that they are in it.
	// Repeating it changes nothing; Conflict for a revoked machine.
	Limit(ctx context.Context, user identity.UserID, id identity.MachineID, only identity.TenantID) (Machine, error)
	// Authenticate returns who a secret speaks for. Unauthorized for one that is
	// malformed, unknown or revoked, whichever it is.
	Authenticate(ctx context.Context, secret string) (Access, error)
}

// Queries read where a person is signed in.
type Queries interface {
	// List returns the machines where the person is signed in, from the newest.
	// With former, also those where they were.
	List(ctx context.Context, user identity.UserID, former bool, page query.Pagination) (query.Paginated[Machine], error)
	Get(ctx context.Context, user identity.UserID, id identity.MachineID) (Machine, error)
}

// Repository persists machines. Another tenant's are NotFound.
type Repository interface {
	Create(ctx context.Context, machine Machine) error
	// Lock returns the machine and holds it until the transaction ends.
	Lock(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.MachineID) (Machine, error)
	// Update stores the revocation and the limit.
	Update(ctx context.Context, machine Machine) error
	// FindByHash returns NotFound for a hash nobody holds.
	FindByHash(ctx context.Context, tenant identity.TenantID, hash []byte) (Machine, error)
	// MarkUsed stores when the machine was last used, unless a later use is stored.
	MarkUsed(ctx context.Context, tenant identity.TenantID, id identity.MachineID, at time.Time) error
}

// Finder finds the machines of a person, whichever team they signed in to.
type Finder interface {
	// FindByUser returns NotFound for a machine that is not the person's.
	FindByUser(ctx context.Context, user identity.UserID, id identity.MachineID) (Machine, error)
	// ListByUser returns the revoked ones only with former.
	ListByUser(ctx context.Context, user identity.UserID, former bool, page query.Pagination) (query.Paginated[Machine], error)
}

// Store is what an adapter implements.
type Store interface {
	Repository
	Finder
}
