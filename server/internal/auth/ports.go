package auth

import (
	"context"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
)

// Commands change authentication state.
type Commands interface {
	// BeginLogin prepares an authorization-code + PKCE sign-in.
	BeginLogin(ctx context.Context) (Login, error)
	// CompleteLogin exchanges the callback code and opens a session.
	CompleteLogin(ctx context.Context, code, verifier string) (Grant, error)
	// BeginDevice starts a sign-in for a program.
	BeginDevice(ctx context.Context) (Device, error)
	// CompleteDevice returns who approved the sign-in, once. Until then it
	// fails with ErrDevice. It opens no session.
	CompleteDevice(ctx context.Context, code string) (identity.Principal, error)
	// Logout ends the session and returns where to send the browser to end
	// the provider's session as well.
	Logout(ctx context.Context, sessionToken string) (redirect string, err error)
}

// Queries authenticate callers.
type Queries interface {
	// Session resolves a browser session cookie to its principal, refreshing
	// provider tokens when needed.
	Session(ctx context.Context, sessionToken string) (identity.Principal, error)
	// Bearer resolves an access token presented by an API/MCP client.
	Bearer(ctx context.Context, accessToken string) (identity.Principal, error)
}

// Authorizer decides whether a principal may do something. The iamkit adapter
// enforces the permissions granted by iamkit; the fake serves tests.
type Authorizer interface {
	Authorize(ctx context.Context, principal identity.Principal, required permission.Permission) error
}

// Verifier validates an access token against the trust boundaries (issuer,
// audience, environment, application, resource) and reduces it to Claims.
type Verifier interface {
	Verify(ctx context.Context, accessToken string) (Claims, error)
}

// Provider is the identity provider's OAuth/OIDC surface.
type Provider interface {
	AuthorizeURL(params AuthorizeParams) string
	Exchange(ctx context.Context, code, verifier string) (Tokens, error)
	AuthorizeDevice(ctx context.Context) (Device, error)
	// PollDevice fails with ErrDevice while there are no tokens to give.
	PollDevice(ctx context.Context, code string) (Tokens, error)
	Refresh(ctx context.Context, refreshToken string) (Tokens, error)
	Revoke(ctx context.Context, token string) error
	UserInfo(ctx context.Context, accessToken string) (Profile, error)
	EndSessionURL(idToken, redirect, state string) string
}

// Repository persists browser sessions.
type Repository interface {
	Create(ctx context.Context, session Session) error
	FindByTokenHash(ctx context.Context, hash []byte) (Session, error)
	UpdateTokens(ctx context.Context, id identity.SessionID, tokens Session) error
	Delete(ctx context.Context, id identity.SessionID) error
	DeleteExpired(ctx context.Context, now time.Time) (int, error)
}
