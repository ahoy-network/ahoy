// Package authsvc implements auth.Commands and auth.Queries.
package authsvc

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/auth"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/platform"
	"github.com/ahoy-network/ahoy/server/internal/txn"
)

// refreshLeeway: refresh the provider access token this long before it expires.
const refreshLeeway = 30 * time.Second

// Options configure the service.
type Options struct {
	SessionTTL    time.Duration
	PostLogoutURL string // must be registered in the provider
}

// Service orchestrates sign-in, sessions and bearer authentication.
type Service struct {
	provider auth.Provider
	verifier auth.Verifier
	repo     auth.Repository
	tenants  platform.TenantResolver
	tx       txn.Runner
	events   event.Publisher
	opts     Options
	log      *slog.Logger
	now      func() time.Time

	refreshMu sync.Mutex // serialises refreshes: refresh tokens may rotate
}

var (
	_ auth.Commands = (*Service)(nil)
	_ auth.Queries  = (*Service)(nil)
)

// New builds the service.
func New(provider auth.Provider, verifier auth.Verifier, repo auth.Repository, tenants platform.TenantResolver, tx txn.Runner, events event.Publisher, opts Options, log *slog.Logger) *Service {
	return &Service{provider: provider, verifier: verifier, repo: repo, tenants: tenants, tx: tx, events: events, opts: opts, log: log, now: time.Now}
}

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", errx.Wrap(err, "random token", errx.TypeInternal)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// HashToken is the stored form of a session token.
func HashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// BeginLogin generates state, nonce and the PKCE pair and builds the URL.
func (s *Service) BeginLogin(context.Context) (auth.Login, error) {
	var l auth.Login
	var err error
	if l.State, err = randomToken(24); err != nil {
		return l, err
	}
	if l.Nonce, err = randomToken(24); err != nil {
		return l, err
	}
	if l.Verifier, err = randomToken(48); err != nil {
		return l, err
	}
	challenge := sha256.Sum256([]byte(l.Verifier))
	l.URL = s.provider.AuthorizeURL(auth.AuthorizeParams{
		State: l.State, Nonce: l.Nonce, CodeChallenge: base64.RawURLEncoding.EncodeToString(challenge[:]),
	})
	return l, nil
}

// CompleteLogin exchanges the code, verifies the token and opens a session.
func (s *Service) CompleteLogin(ctx context.Context, code, verifier string) (auth.Grant, error) {
	if code == "" || verifier == "" {
		return auth.Grant{}, errx.Validation("authorization code is required")
	}
	tokens, err := s.provider.Exchange(ctx, code, verifier)
	if err != nil {
		return auth.Grant{}, err
	}
	claims, err := s.verifier.Verify(ctx, tokens.Access)
	if err != nil {
		return auth.Grant{}, err
	}
	tenant, err := s.tenants.Resolve(ctx, claims.Organization)
	if err != nil {
		return auth.Grant{}, err
	}
	profile, err := s.provider.UserInfo(ctx, tokens.Access)
	if err != nil {
		s.log.Warn("userinfo failed; continuing without profile", "err", err)
		profile = auth.Profile{}
	}
	cookie, err := randomToken(32)
	if err != nil {
		return auth.Grant{}, err
	}
	now := s.now().UTC()
	session := auth.Session{
		ID: identity.NewSessionID(), Tenant: tenant.ID, User: claims.User, Organization: claims.Organization,
		TokenHash: HashToken(cookie), Email: profile.Email, Name: profile.Name,
		AccessToken: tokens.Access, RefreshToken: tokens.Refresh, IDToken: tokens.ID,
		AccessExpiresAt: s.accessExpiry(now, tokens, claims),
		ExpiresAt:       now.Add(s.opts.SessionTTL), CreatedAt: now,
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Create(ctx, session); err != nil {
			return err
		}
		return s.events.Publish(ctx, auth.NewSignedIn(session))
	})
	if err != nil {
		return auth.Grant{}, err
	}
	return auth.Grant{Token: cookie, Principal: principal(session, claims), ExpiresAt: session.ExpiresAt}, nil
}

// BeginDevice starts a sign-in for a program.
func (s *Service) BeginDevice(ctx context.Context) (auth.Device, error) {
	return s.provider.AuthorizeDevice(ctx)
}

// CompleteDevice returns who approved the sign-in. The provider's tokens have
// told all they are needed for, so they are revoked and never stored.
func (s *Service) CompleteDevice(ctx context.Context, code string) (identity.Principal, error) {
	if code == "" {
		return identity.Principal{}, errx.Validation("device code is required")
	}
	tokens, err := s.provider.PollDevice(ctx, code)
	if err != nil {
		return identity.Principal{}, err
	}
	defer s.discard(ctx, tokens)
	claims, err := s.verifier.Verify(ctx, tokens.Access)
	if err != nil {
		return identity.Principal{}, err
	}
	tenant, err := s.tenants.Resolve(ctx, claims.Organization)
	if err != nil {
		return identity.Principal{}, err
	}
	person := auth.Session{Tenant: tenant.ID, User: claims.User, Organization: claims.Organization, CreatedAt: s.now().UTC()}
	if profile, err := s.provider.UserInfo(ctx, tokens.Access); err != nil {
		s.log.Warn("userinfo failed; continuing without profile", "err", err)
	} else {
		person.Name, person.Email = profile.Name, profile.Email
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error { return s.events.Publish(ctx, auth.NewSignedIn(person)) })
	if err != nil {
		return identity.Principal{}, err
	}
	return principal(person, claims), nil
}

// discard revokes tokens nobody will use, best effort.
func (s *Service) discard(ctx context.Context, tokens auth.Tokens) {
	for _, token := range []string{tokens.Refresh, tokens.Access} {
		if token == "" {
			continue
		}
		if err := s.provider.Revoke(ctx, token); err != nil {
			s.log.Warn("revoke device token failed", "err", err)
		}
	}
}

func (s *Service) accessExpiry(now time.Time, t auth.Tokens, c auth.Claims) time.Time {
	if !c.ExpiresAt.IsZero() {
		return c.ExpiresAt.UTC()
	}
	return now.Add(t.ExpiresIn)
}

func principal(s auth.Session, c auth.Claims) identity.Principal {
	return identity.Principal{
		User: s.User, Organization: s.Organization, Tenant: s.Tenant, Session: s.ID,
		Email: s.Email, Name: s.Name, Permissions: c.Permissions,
	}
}

// Session resolves a cookie token to a principal.
func (s *Service) Session(ctx context.Context, token string) (identity.Principal, error) {
	if token == "" {
		return identity.Principal{}, errx.Unauthorized("authentication required")
	}
	session, err := s.repo.FindByTokenHash(ctx, HashToken(token))
	if err != nil {
		if hasType(err, errx.TypeNotFound) {
			return identity.Principal{}, errx.Unauthorized("session not found")
		}
		return identity.Principal{}, err
	}
	now := s.now()
	if !now.Before(session.ExpiresAt) {
		_ = s.repo.Delete(ctx, session.ID)
		return identity.Principal{}, errx.Unauthorized("session expired")
	}
	if !now.Add(refreshLeeway).Before(session.AccessExpiresAt) {
		if session, err = s.refresh(ctx, session); err != nil {
			return identity.Principal{}, err
		}
	}
	claims, err := s.verifier.Verify(ctx, session.AccessToken)
	if err != nil {
		return identity.Principal{}, err
	}
	return principal(session, claims), nil
}

func hasType(err error, t errx.Type) bool {
	var ex *errx.Error
	return errors.As(err, &ex) && ex.Type == t
}

// refresh renews the provider tokens. A refused refresh ends the session; an
// outage only fails the request.
func (s *Service) refresh(ctx context.Context, stale auth.Session) (auth.Session, error) {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	// Another request may have refreshed while we waited for the lock.
	current, err := s.repo.FindByTokenHash(ctx, stale.TokenHash)
	if hasType(err, errx.TypeNotFound) {
		return stale, errx.Unauthorized("session not found")
	}
	if err != nil {
		return stale, err
	}
	if s.now().Add(refreshLeeway).Before(current.AccessExpiresAt) {
		return current, nil
	}
	if current.RefreshToken == "" {
		_ = s.repo.Delete(ctx, current.ID)
		return current, errx.Unauthorized("session expired")
	}
	tokens, err := s.provider.Refresh(ctx, current.RefreshToken)
	if err != nil {
		if hasType(err, errx.TypeExternal) {
			return current, err // provider unreachable: keep the session, fail this request
		}
		_ = s.repo.Delete(ctx, current.ID)
		return current, errx.Unauthorized("session expired")
	}
	claims, err := s.verifier.Verify(ctx, tokens.Access)
	if hasType(err, errx.TypeAuthorization) {
		_ = s.repo.Delete(ctx, current.ID)
		return current, err
	}
	if err != nil {
		// The old refresh token may be spent: store the new ones unverified.
		// Nobody gets a principal from them before they are verified.
		s.log.Warn("cannot verify refreshed tokens yet", "err", err)
		claims = auth.Claims{}
	}
	current.AccessToken = tokens.Access
	if tokens.Refresh != "" {
		current.RefreshToken = tokens.Refresh
	}
	if tokens.ID != "" {
		current.IDToken = tokens.ID
	}
	current.AccessExpiresAt = s.accessExpiry(s.now().UTC(), tokens, claims)
	if err := s.repo.UpdateTokens(ctx, current.ID, current); err != nil {
		return current, err
	}
	return current, nil
}

// Bearer authenticates an access token presented directly.
func (s *Service) Bearer(ctx context.Context, token string) (identity.Principal, error) {
	if token == "" {
		return identity.Principal{}, errx.Unauthorized("authentication required")
	}
	claims, err := s.verifier.Verify(ctx, token)
	if err != nil {
		return identity.Principal{}, err
	}
	tenant, err := s.tenants.Resolve(ctx, claims.Organization)
	if hasType(err, errx.TypeNotFound) {
		return identity.Principal{}, errx.Unauthorized("token is from another organization")
	}
	if err != nil {
		return identity.Principal{}, err
	}
	return identity.Principal{
		User: claims.User, Organization: claims.Organization, Tenant: tenant.ID, Permissions: claims.Permissions,
	}, nil
}

// Logout deletes the session, revokes the refresh token (best effort) and
// returns the provider's end-session URL.
func (s *Service) Logout(ctx context.Context, token string) (string, error) {
	fallback := s.opts.PostLogoutURL
	if token == "" {
		return fallback, nil
	}
	session, err := s.repo.FindByTokenHash(ctx, HashToken(token))
	if err != nil {
		var ex *errx.Error
		if errors.As(err, &ex) && ex.Type == errx.TypeNotFound {
			return fallback, nil
		}
		return "", err
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Delete(ctx, session.ID); err != nil {
			return err
		}
		return s.events.Publish(ctx, auth.NewSignedOut(session, s.now().UTC()))
	})
	if err != nil {
		return "", err
	}
	if session.RefreshToken != "" {
		if err := s.provider.Revoke(ctx, session.RefreshToken); err != nil {
			s.log.Warn("revoke refresh token failed", "err", err)
		}
	}
	return s.provider.EndSessionURL(session.IDToken, s.opts.PostLogoutURL, ""), nil
}
