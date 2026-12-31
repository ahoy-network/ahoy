package live

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Commands tell people that something changed.
type Commands interface {
	// Announce sends n to every replica, when the caller's transaction commits
	// if there is one.
	Announce(ctx context.Context, n Notice) error
}

// Presence knows who has Ahoy in front of them.
type Presence interface {
	// Here says that someone has, again while it lasts, and tells the team when
	// they had not before.
	Here(ctx context.Context, tenant identity.TenantID, user identity.UserID) error
}

// Queries let a person listen.
type Queries interface {
	// Subscribe starts with Sync, and hears everything in those tenants from
	// then on.
	Subscribe(user identity.UserID, tenants ...identity.TenantID) Subscription
}

// Subscription is one connection of a person.
type Subscription interface {
	// Ready receives when Take has something to return.
	Ready() <-chan struct{}
	// Take returns the pending signals and clears them.
	Take() Signals
	// Done is closed when the server is stopping.
	Done() <-chan struct{}
	// Close stops listening.
	Close()
}

// Announcer carries notices to every replica, this one included.
type Announcer interface {
	Announce(ctx context.Context, n Notice) error
}

// Receiver takes what an Announcer carried.
type Receiver interface {
	Deliver(ctx context.Context, n Notice)
	// Resync tells everyone connected that notices may have been lost.
	Resync()
}
