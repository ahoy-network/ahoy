// Package authfake is the in-memory auth adapter set for tests: a fake
// Authorizer with explicit grants, a fake Provider/Verifier pair that mints
// opaque tokens, and an in-memory session Repository.
package authfake

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/auth"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
)

// Authorizer allows exactly the configured permissions, ignoring the
// principal's own list (or, with FromPrincipal, honouring it).
type Authorizer struct {
	Allowed       map[permission.Permission]bool
	FromPrincipal bool
}

var _ auth.Authorizer = Authorizer{}

// Allow returns an Authorizer granting the given permissions.
func Allow(perms ...permission.Permission) Authorizer {
	a := Authorizer{Allowed: map[permission.Permission]bool{}}
	for _, p := range perms {
		a.Allowed[p] = true
	}
	return a
}

// Authorize implements auth.Authorizer.
func (a Authorizer) Authorize(_ context.Context, p identity.Principal, required permission.Permission) error {
	if a.Allowed[required] || (a.FromPrincipal && p.Has(required)) {
		return nil
	}
	return errx.Forbidden("missing permission "+string(required)).WithDetail("permission", string(required))
}

// Provider is a scriptable identity provider. Codes are redeemed with
// Codes[code]; tokens are verified by the Verifier sharing its Tokens map.
type Provider struct {
	mu        sync.Mutex
	Codes     map[string]Identity // authorization code -> identity
	Tokens    map[string]Identity // access token -> identity
	Refreshes map[string]Identity // refresh token -> identity
	Approved  map[string]Identity // device code -> who approved it
	Refused   map[string]string   // device code -> the auth.CodeDevice… it answers with
	Revoked   []string
	FailNext  error
	seq       int
}

// Identity is a fake signed-in person.
type Identity struct {
	User        identity.UserID
	Org         identity.OrganizationID
	Email, Name string
	Permissions []permission.Permission
	TTL         time.Duration
}

var _ auth.Provider = (*Provider)(nil)

// NewProvider returns an empty fake provider.
func NewProvider() *Provider {
	return &Provider{
		Codes: map[string]Identity{}, Tokens: map[string]Identity{}, Refreshes: map[string]Identity{},
		Approved: map[string]Identity{}, Refused: map[string]string{},
	}
}

// AuthorizeURL implements auth.Provider.
func (p *Provider) AuthorizeURL(a auth.AuthorizeParams) string {
	return "https://idp.test/authorize?state=" + a.State + "&challenge=" + a.CodeChallenge
}

func (p *Provider) mint(id Identity) auth.Tokens {
	p.seq++
	access, refresh := fmt.Sprintf("access-%d", p.seq), fmt.Sprintf("refresh-%d", p.seq)
	p.Tokens[access], p.Refreshes[refresh] = id, id
	ttl := id.TTL
	if ttl == 0 {
		ttl = time.Hour
	}
	return auth.Tokens{Access: access, Refresh: refresh, ID: "id-" + access, ExpiresIn: ttl}
}

// Exchange implements auth.Provider.
func (p *Provider) Exchange(_ context.Context, code, _ string) (auth.Tokens, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.takeFailure(); err != nil {
		return auth.Tokens{}, err
	}
	id, ok := p.Codes[code]
	if !ok {
		return auth.Tokens{}, errx.Unauthorized("invalid authorization code")
	}
	delete(p.Codes, code)
	return p.mint(id), nil
}

// AuthorizeDevice implements auth.Provider.
func (p *Provider) AuthorizeDevice(context.Context) (auth.Device, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.takeFailure(); err != nil {
		return auth.Device{}, err
	}
	p.seq++
	user := fmt.Sprintf("USER-%d", p.seq)
	return auth.Device{
		Code: fmt.Sprintf("device-%d", p.seq), UserCode: user, URL: "https://idp.test/device",
		DirectURL: "https://idp.test/device?user_code=" + user, ExpiresIn: 10 * time.Minute, Interval: 5 * time.Second,
	}, nil
}

// PollDevice implements auth.Provider. A code nobody decided on is pending.
func (p *Provider) PollDevice(_ context.Context, code string) (auth.Tokens, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.takeFailure(); err != nil {
		return auth.Tokens{}, err
	}
	if refused, ok := p.Refused[code]; ok {
		return auth.Tokens{}, auth.ErrDevice(refused)
	}
	id, ok := p.Approved[code]
	if !ok {
		return auth.Tokens{}, auth.ErrDevice(auth.CodeDevicePending)
	}
	delete(p.Approved, code)
	return p.mint(id), nil
}

// Refresh implements auth.Provider.
func (p *Provider) Refresh(_ context.Context, refresh string) (auth.Tokens, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.takeFailure(); err != nil {
		return auth.Tokens{}, err
	}
	id, ok := p.Refreshes[refresh]
	if !ok {
		return auth.Tokens{}, errx.Unauthorized("invalid refresh token")
	}
	delete(p.Refreshes, refresh)
	return p.mint(id), nil
}

func (p *Provider) takeFailure() error {
	err := p.FailNext
	p.FailNext = nil
	return err
}

// Revoke implements auth.Provider.
func (p *Provider) Revoke(_ context.Context, token string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.Revoked = append(p.Revoked, token)
	return nil
}

// UserInfo implements auth.Provider.
func (p *Provider) UserInfo(_ context.Context, access string) (auth.Profile, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	id, ok := p.Tokens[access]
	if !ok {
		return auth.Profile{}, errx.Unauthorized("invalid token")
	}
	return auth.Profile{Email: id.Email, Name: id.Name}, nil
}

// EndSessionURL implements auth.Provider.
func (p *Provider) EndSessionURL(idToken, redirect, _ string) string {
	return "https://idp.test/logout?id_token_hint=" + idToken + "&redirect=" + redirect
}

// Verifier validates tokens minted by a Provider.
type Verifier struct {
	P   *Provider
	Now func() time.Time
}

var _ auth.Verifier = Verifier{}

// Verify implements auth.Verifier.
func (v Verifier) Verify(_ context.Context, token string) (auth.Claims, error) {
	v.P.mu.Lock()
	defer v.P.mu.Unlock()
	id, ok := v.P.Tokens[token]
	if !ok {
		return auth.Claims{}, errx.Unauthorized("invalid or expired token")
	}
	now := time.Now
	if v.Now != nil {
		now = v.Now
	}
	ttl := id.TTL
	if ttl == 0 {
		ttl = time.Hour
	}
	return auth.Claims{User: id.User, Organization: id.Org, Permissions: id.Permissions, ExpiresAt: now().Add(ttl)}, nil
}

// Repository is an in-memory auth.Repository.
type Repository struct {
	mu       sync.Mutex
	sessions map[identity.SessionID]auth.Session

	// FailFind, when set, answers each FindByTokenHash; nil lets it through.
	FailFind func() error
}

var _ auth.Repository = (*Repository)(nil)

// NewRepository returns an empty repository.
func NewRepository() *Repository {
	return &Repository{sessions: map[identity.SessionID]auth.Session{}}
}

// Create implements auth.Repository.
func (r *Repository) Create(_ context.Context, s auth.Session) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sessions[s.ID] = s
	return nil
}

// FindByTokenHash implements auth.Repository.
func (r *Repository) FindByTokenHash(_ context.Context, hash []byte) (auth.Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.FailFind != nil {
		if err := r.FailFind(); err != nil {
			return auth.Session{}, err
		}
	}
	for _, s := range r.sessions {
		if string(s.TokenHash) == string(hash) {
			return s, nil
		}
	}
	return auth.Session{}, errx.NotFound("session not found")
}

// UpdateTokens implements auth.Repository.
func (r *Repository) UpdateTokens(_ context.Context, id identity.SessionID, t auth.Session) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.sessions[id]
	if !ok {
		return errx.NotFound("session not found")
	}
	s.AccessToken, s.RefreshToken, s.IDToken, s.AccessExpiresAt = t.AccessToken, t.RefreshToken, t.IDToken, t.AccessExpiresAt
	r.sessions[id] = s
	return nil
}

// Delete implements auth.Repository.
func (r *Repository) Delete(_ context.Context, id identity.SessionID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.sessions, id)
	return nil
}

// DeleteExpired implements auth.Repository.
func (r *Repository) DeleteExpired(_ context.Context, now time.Time) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for id, s := range r.sessions {
		if !now.Before(s.ExpiresAt) {
			delete(r.sessions, id)
			n++
		}
	}
	return n, nil
}

// Len reports how many sessions are stored.
func (r *Repository) Len() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.sessions)
}
