package audit

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
)

// Commands append to the log.
type Commands interface {
	// Record appends an entry; one already recorded is ignored.
	Record(ctx context.Context, entry Entry) error
}

// Queries read the log.
type Queries interface {
	// List returns entries, newest first.
	List(ctx context.Context, tenant identity.TenantID, filter Filter, page query.Pagination) (query.Paginated[Entry], error)
}

// Repository persists the log. It has no way to change or remove an entry.
type Repository interface {
	Append(ctx context.Context, entry Entry) error
	List(ctx context.Context, tenant identity.TenantID, filter Filter, page query.Pagination) (query.Paginated[Entry], error)
}
