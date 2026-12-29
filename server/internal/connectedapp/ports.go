package connectedapp

import (
	"context"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Commands change which apps act for a person. Someone else's app is NotFound.
type Commands interface {
	// Authenticate returns who a token speaks for, and connects the app the
	// first time it is used. Unauthorized for any token that does not count; any
	// other error means it could not be checked.
	Authenticate(ctx context.Context, token string) (Access, error)
	// Held checks that the app is connected and has been since that moment.
	// Unauthorized when it is not.
	Held(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.ConnectedAppID, since time.Time) error
	// Disconnect stops the app at once. Repeating it changes nothing.
	Disconnect(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.ConnectedAppID) (App, error)
	// Enroll lets someone sign in from apps, whichever way they came into the
	// team. Repeating it changes nothing.
	Enroll(ctx context.Context, tenant identity.TenantID, user identity.UserID) error
	// DisconnectAll stops every app of someone who left the team.
	DisconnectAll(ctx context.Context, tenant identity.TenantID, user identity.UserID) error
}

// Queries read the apps of a person.
type Queries interface {
	// List returns the connected ones, the latest first.
	List(ctx context.Context, tenant identity.TenantID, user identity.UserID) ([]App, error)
}

// Verifier checks the tokens of apps. Unauthorized for one that is not valid;
// any other error means it could not be checked.
type Verifier interface {
	Verify(ctx context.Context, token string) (Grant, error)
}

// Members are the people of a team, as far as apps are concerned.
type Members interface {
	// HasLeft reports whether someone who was in the team is not any more.
	HasLeft(ctx context.Context, tenant identity.TenantID, user identity.UserID) (bool, error)
}

// Enrollment tells the identity provider who may sign in from an app. It is
// safe to repeat, and does nothing for whoever is not in the team.
type Enrollment interface {
	AllowApps(ctx context.Context, tenant identity.TenantID, user identity.UserID) error
}

// Repository persists apps. Another tenant's are NotFound.
type Repository interface {
	// Create returns false when the person already has that app.
	Create(ctx context.Context, app App) (bool, error)
	// Lock returns the app and holds it until the transaction ends.
	Lock(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.ConnectedAppID) (App, error)
	// Update stores when it was connected, used and disconnected, and which
	// sign-ins count.
	Update(ctx context.Context, app App) error
	Find(ctx context.Context, tenant identity.TenantID, user identity.UserID, client string) (App, error)
	// MarkUsed stores when the app was last used, unless a later use is stored.
	MarkUsed(ctx context.Context, tenant identity.TenantID, id identity.ConnectedAppID, at time.Time) error
	// List returns the connected apps of the person, the latest first.
	List(ctx context.Context, tenant identity.TenantID, user identity.UserID) ([]App, error)
}
