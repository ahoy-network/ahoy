// Package auth is the sign-in domain: browser sessions (BFF cookie, tokens
// held server-side), bearer-token authentication for API/MCP clients, and
// permission checks. IAM is iamkit, but nothing here knows it: the Provider,
// Verifier and Authorizer ports hide it behind adapters.
package auth

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
)

// Tokens is what the identity provider hands out after a code exchange or a
// refresh.
type Tokens struct {
	Access    string
	Refresh   string
	ID        string
	ExpiresIn time.Duration
}

// Profile is what the provider knows about the signed-in person.
type Profile struct {
	Email string
	Name  string
}

// Claims is a verified access token, already reduced to what Ahoy uses.
type Claims struct {
	User         identity.UserID
	Organization identity.OrganizationID
	Permissions  []permission.Permission
	ExpiresAt    time.Time
}

// AuthorizeParams build the provider's authorization URL.
type AuthorizeParams struct {
	State         string
	Nonce         string
	CodeChallenge string
}

// Session is a browser session. The cookie carries a random token; only its
// hash is stored. Tokens are the provider's, kept server-side.
type Session struct {
	ID              identity.SessionID
	Tenant          identity.TenantID
	User            identity.UserID
	Organization    identity.OrganizationID
	TokenHash       []byte
	Email           string
	Name            string
	AccessToken     string
	RefreshToken    string
	IDToken         string
	AccessExpiresAt time.Time
	ExpiresAt       time.Time
	CreatedAt       time.Time
}

// Login is the state of a sign-in in flight. State, Verifier and Nonce must
// come back (sealed in a short-lived cookie) at the callback.
type Login struct {
	URL      string
	State    string
	Verifier string
	Nonce    string
}

// Device is a sign-in started by a program without a browser of its own: the
// person approves UserCode at URL, on any device, while the program asks with
// Code every Interval.
type Device struct {
	Code      string
	UserCode  string
	URL       string
	DirectURL string // URL with the user code filled in
	ExpiresIn time.Duration
	Interval  time.Duration
}

// Codes of the errors a device sign-in answers with while it has no result.
const (
	CodeDevicePending  = "authorization_pending" // the person has not decided
	CodeDeviceSlowDown = "slow_down"             // asked too soon: wait longer
	CodeDeviceExpired  = "expired_token"
	CodeDeviceDenied   = "access_denied"
)

var deviceMessages = map[string]string{
	CodeDevicePending:  "the sign-in is waiting for approval",
	CodeDeviceSlowDown: "asking too often; wait longer between attempts",
	CodeDeviceExpired:  "the sign-in expired; start again",
	CodeDeviceDenied:   "the sign-in was refused",
}

// ErrDevice is the error with one of the codes above.
func ErrDevice(code string) error {
	e := errx.Business(deviceMessages[code])
	e.Code = code
	return e
}

// Grant is a new session: the cookie value and the principal it stands for.
type Grant struct {
	Token     string
	Principal identity.Principal
	ExpiresAt time.Time
}
