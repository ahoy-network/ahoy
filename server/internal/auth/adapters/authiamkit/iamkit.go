// Package authiamkit adapts iamkit to the auth ports using the official Go
// SDK (sdk/authclient): OAuth code+PKCE exchange, JWKS or online token
// validation, and claims-based authorization. It is one of the only packages
// that imports iamkit types; nothing from the SDK leaks out of it.
package authiamkit

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Abraxas-365/iamkit/sdk/apierror"
	"github.com/Abraxas-365/iamkit/sdk/authclient"
	"github.com/ahoy-network/ahoy/server/internal/auth"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
)

// Boundaries are the trust boundaries every token must satisfy. A zero value
// in any required field means "not configured" and fails at construction.
type Boundaries struct {
	URL            string // server-to-server base URL of iamkit
	PublicURL      string // browser-facing base URL (authorize, end_session)
	Issuer         string // `iss` of tokens
	Audience       string
	EnvironmentID  string
	OrganizationID string // the organization sign-ins are scoped to
	ApplicationID  string
	ResourceID     string
	ClientID       string // public OAuth client of the application
	RedirectURI    string
}

// Validate reports every missing boundary.
func (b Boundaries) Validate() error {
	var missing []string
	for name, v := range map[string]string{
		"url": b.URL, "public url": b.PublicURL, "issuer": b.Issuer, "audience": b.Audience,
		"environment id": b.EnvironmentID, "organization id": b.OrganizationID, "application id": b.ApplicationID,
		"resource id": b.ResourceID, "client id": b.ClientID, "redirect uri": b.RedirectURI,
	} {
		if v == "" {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return errx.Validation("iamkit boundaries not configured: " + strings.Join(missing, ", "))
	}
	return nil
}

// Provider implements auth.Provider over iamkit's OAuth endpoints.
type Provider struct {
	b     Boundaries
	oauth *authclient.OAuthClient
}

var _ auth.Provider = (*Provider)(nil)

// NewProvider builds the OAuth provider. hc may be nil.
func NewProvider(b Boundaries, hc *http.Client) (*Provider, error) {
	if err := b.Validate(); err != nil {
		return nil, err
	}
	var opts []authclient.OAuthOption
	if hc != nil {
		opts = append(opts, authclient.WithOAuthHTTPClient(hc))
	}
	// Public client (PKCE): no secret. Token calls go server-to-server.
	return &Provider{b: b, oauth: authclient.NewOAuth(b.URL, b.ClientID, "", opts...)}, nil
}

// AuthorizeURL builds the browser-facing authorization URL.
func (p *Provider) AuthorizeURL(a auth.AuthorizeParams) string {
	q := url.Values{
		"client_id":             {p.b.ClientID},
		"response_type":         {"code"},
		"redirect_uri":          {p.b.RedirectURI},
		"scope":                 {"openid profile email offline_access"},
		"state":                 {a.State},
		"nonce":                 {a.Nonce},
		"code_challenge":        {a.CodeChallenge},
		"code_challenge_method": {"S256"},
		"organization_id":       {p.b.OrganizationID},
	}
	return strings.TrimRight(p.b.PublicURL, "/") + "/oauth/authorize?" + q.Encode()
}

// Exchange trades the authorization code for tokens.
func (p *Provider) Exchange(ctx context.Context, code, verifier string) (auth.Tokens, error) {
	t, err := p.oauth.Exchange(ctx, code, p.b.RedirectURI, verifier)
	if err != nil {
		return auth.Tokens{}, mapOAuthError(err, "sign-in failed")
	}
	return tokens(t), nil
}

// AuthorizeDevice starts a device authorization (RFC 8628). It cannot name the
// organization, as AuthorizeURL does; the Verifier refuses any other.
func (p *Provider) AuthorizeDevice(ctx context.Context) (auth.Device, error) {
	d, err := p.oauth.AuthorizeDevice(ctx, "openid", "profile", "email")
	if err != nil {
		var oe *authclient.OAuthError
		if errors.As(err, &oe) && oe.Code == "unauthorized_client" {
			return auth.Device{}, errx.Wrap(err, "this server does not offer signing in from a program; its administrator has to run `ahoy-server bootstrap`", errx.TypeBusiness)
		}
		return auth.Device{}, errx.Wrap(err, "sign-in could not start", errx.TypeExternal)
	}
	return auth.Device{
		Code: d.DeviceCode, UserCode: d.UserCode, URL: d.VerificationURI, DirectURL: d.VerificationURIComplete,
		ExpiresIn: time.Duration(d.ExpiresIn) * time.Second, Interval: time.Duration(d.Interval) * time.Second,
	}, nil
}

// PollDevice asks once for the tokens of a device authorization.
func (p *Provider) PollDevice(ctx context.Context, code string) (auth.Tokens, error) {
	t, err := p.oauth.PollDevice(ctx, code)
	if err != nil {
		var oe *authclient.OAuthError
		if errors.As(err, &oe) {
			switch {
			case oe.Code == authclient.DeviceAuthorizationPending:
				return auth.Tokens{}, auth.ErrDevice(auth.CodeDevicePending)
			case oe.Code == authclient.DeviceSlowDown, oe.HTTPStatus == http.StatusTooManyRequests:
				return auth.Tokens{}, auth.ErrDevice(auth.CodeDeviceSlowDown)
			case oe.Code == authclient.DeviceExpired:
				return auth.Tokens{}, auth.ErrDevice(auth.CodeDeviceExpired)
			case oe.Code == authclient.DeviceAccessDenied:
				return auth.Tokens{}, auth.ErrDevice(auth.CodeDeviceDenied)
			}
		}
		return auth.Tokens{}, mapOAuthError(err, "sign-in failed")
	}
	return tokens(t), nil
}

// Refresh renews tokens with a refresh token.
func (p *Provider) Refresh(ctx context.Context, refreshToken string) (auth.Tokens, error) {
	t, err := p.oauth.Refresh(ctx, refreshToken)
	if err != nil {
		return auth.Tokens{}, mapOAuthError(err, "session refresh failed")
	}
	return tokens(t), nil
}

// Revoke revokes a token.
func (p *Provider) Revoke(ctx context.Context, token string) error {
	return mapOAuthError(p.oauth.Revoke(ctx, token), "revoke failed")
}

// UserInfo reads the signed-in user's profile.
func (p *Provider) UserInfo(ctx context.Context, accessToken string) (auth.Profile, error) {
	u, err := p.oauth.UserInfo(ctx, accessToken)
	if err != nil {
		return auth.Profile{}, mapOAuthError(err, "userinfo failed")
	}
	return auth.Profile{Email: u.Email, Name: u.Name}, nil
}

// EndSessionURL is the browser-facing RP-initiated logout URL.
func (p *Provider) EndSessionURL(idToken, redirect, state string) string {
	public := authclient.NewOAuth(p.b.PublicURL, p.b.ClientID, "")
	return public.EndSessionURL(idToken, redirect, state)
}

func tokens(t authclient.OAuthTokens) auth.Tokens {
	return auth.Tokens{Access: t.AccessToken, Refresh: t.RefreshToken, ID: t.IDToken, ExpiresIn: time.Duration(t.ExpiresIn) * time.Second}
}

// mapOAuthError turns SDK failures into typed errors: a 4xx from iamkit means
// the credentials were refused; anything else means iamkit is unavailable.
func mapOAuthError(err error, message string) error {
	if err == nil {
		return nil
	}
	var oe *authclient.OAuthError
	if errors.As(err, &oe) && oe.HTTPStatus >= 400 && oe.HTTPStatus < 500 {
		return errx.Wrap(err, message, errx.TypeAuthorization)
	}
	return errx.Wrap(err, message, errx.TypeExternal)
}

// Verifier implements auth.Verifier.
type Verifier struct {
	b          Boundaries
	keys       *authclient.KeySet // offline (JWKS) validation
	introspect *authclient.Client // online validation when keys is nil
}

var _ auth.Verifier = (*Verifier)(nil)

// NewJWKSVerifier validates tokens offline against iamkit's published keys
// (cached, refreshed on unknown kid). Revocation is not observed until expiry.
func NewJWKSVerifier(b Boundaries, hc *http.Client) (*Verifier, error) {
	if err := b.Validate(); err != nil {
		return nil, err
	}
	return &Verifier{b: b, keys: authclient.NewKeySet(strings.TrimRight(b.URL, "/")+"/.well-known/jwks.json", hc)}, nil
}

// NewIntrospectVerifier asks iamkit on every validation: slower, but sees
// revocation immediately.
func NewIntrospectVerifier(b Boundaries, hc *http.Client) (*Verifier, error) {
	if err := b.Validate(); err != nil {
		return nil, err
	}
	var opts []authclient.Option
	if hc != nil {
		opts = append(opts, authclient.WithHTTPClient(hc))
	}
	return &Verifier{b: b, introspect: authclient.New(b.URL, opts...)}, nil
}

// Verify validates the token against every boundary and reduces its claims.
func (v *Verifier) Verify(ctx context.Context, token string) (auth.Claims, error) {
	var c *authclient.Claims
	var err error
	if v.keys != nil {
		c, err = authclient.ValidateWithKeySet(ctx, token, v.keys, v.b.Issuer, v.b.Audience, v.b.EnvironmentID, v.b.ApplicationID, v.b.ResourceID)
	} else {
		c, err = v.introspect.Introspect(ctx, token, v.b.Issuer, v.b.Audience, v.b.EnvironmentID, v.b.ApplicationID, v.b.ResourceID)
	}
	if err != nil {
		var ae *apierror.Error
		if errors.As(err, &ae) && ae.HTTPStatus >= 400 && ae.HTTPStatus < 500 {
			return auth.Claims{}, errx.Unauthorized("invalid or expired token")
		}
		return auth.Claims{}, errx.Wrap(err, "token validation unavailable", errx.TypeExternal)
	}
	return v.claims(c)
}

func (v *Verifier) claims(c *authclient.Claims) (auth.Claims, error) {
	// Only end-user tokens: they alone carry an organization (the tenant).
	if c.Purpose != "application" {
		return auth.Claims{}, errx.Unauthorized("token is not a user token")
	}
	user, err := identity.ParseUserID(c.Subject)
	if err != nil {
		return auth.Claims{}, errx.Unauthorized("token subject is not a user id")
	}
	org, err := identity.ParseOrganizationID(c.OrganizationID)
	if err != nil {
		return auth.Claims{}, errx.Unauthorized("token has no organization")
	}
	// The environment may hold other organizations, whose people have valid
	// tokens for this application.
	if c.OrganizationID != v.b.OrganizationID {
		return auth.Claims{}, errx.Unauthorized("token is from another organization")
	}
	out := auth.Claims{User: user, Organization: org, Permissions: permission.FromStrings(c.Permissions)}
	if c.ExpiresAt != nil {
		out.ExpiresAt = c.ExpiresAt.Time
	}
	return out, nil
}

// Authorizer enforces the permissions iamkit granted in the token.
type Authorizer struct{}

var _ auth.Authorizer = Authorizer{}

// Authorize requires the permission to be among the principal's grants.
func (Authorizer) Authorize(_ context.Context, p identity.Principal, required permission.Permission) error {
	if p.Has(required) {
		return nil
	}
	return errx.Forbidden("missing permission "+string(required)).WithDetail("permission", string(required))
}
