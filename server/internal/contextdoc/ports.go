package contextdoc

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// Commands change a document on behalf of who. One they cannot see, or a
// section they cannot read, is NotFound. A Base that is no longer the current
// version is a Conflict, unless the section already says the same.
type Commands interface {
	Save(ctx context.Context, doc Doc, who room.Participant, section Section, input Save) (View, error)
	// Revert adds a version with the text of an earlier one.
	Revert(ctx context.Context, doc Doc, who room.Participant, section Section, input Revert) (View, error)
}

// Queries read documents as who sees them.
type Queries interface {
	Get(ctx context.Context, doc Doc, who room.Participant) (Document, error)
	// Versions returns them from the newest, without their text.
	Versions(ctx context.Context, doc Doc, who room.Participant, section Section, page query.Pagination) (query.Paginated[View], error)
	Version(ctx context.Context, doc Doc, who room.Participant, section Section, number int64) (View, error)
}

// Repository persists versions.
type Repository interface {
	// Lock returns the current version, number 0 when there is none, and holds
	// the section until the transaction ends. NotFound when the room or
	// workspace is gone.
	Lock(ctx context.Context, doc Doc, section Section) (Version, error)
	// Add stores the version that follows the current one; Conflict if it does
	// not.
	Add(ctx context.Context, doc Doc, v Version) error
	// Current returns the last version of every section someone has written.
	Current(ctx context.Context, doc Doc) ([]Version, error)
	Find(ctx context.Context, doc Doc, section Section, number int64) (Version, error)
	// List returns versions from the newest, without their text.
	List(ctx context.Context, doc Doc, section Section, page query.Pagination) (query.Paginated[Version], error)
}
