// Package connectedapp is the apps of others, such as Claude or ChatGPT, that a
// person let act for them by signing in. The identity provider issues and
// renews their tokens; Ahoy remembers which apps they are and may end one at
// once. A token says who the person is and in which team, and nothing about
// what they may do, which is asked again on every use.
package connectedapp

import (
	"net/url"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// App is an app connected to the account of a person in a team. There is one
// per app, however many chats it has open.
type App struct {
	ID          identity.ConnectedAppID
	Tenant      identity.TenantID
	User        identity.UserID
	Client      string // how the identity provider names it
	Name        string
	ConnectedAt time.Time
	LastUsedAt  time.Time
	// DisconnectedAt is nil while it is connected. Whoever signs in from the app
	// after it connects it again.
	DisconnectedAt *time.Time
	// SignInAfter is set by the last disconnection and never goes back: a token
	// of a sign-in before it stays refused when the app is connected again, from
	// another device maybe.
	SignInAfter *time.Time
}

// clockSkew is how far the clock of the identity provider, which says when
// someone signed in, may be ahead of this one. It also covers that it says so to
// the second.
const clockSkew = 5 * time.Second

// Disconnect ends the app and every sign-in before that moment.
func (a App) Disconnect(at time.Time) App {
	after := at.Add(clockSkew)
	a.DisconnectedAt, a.SignInAfter = &at, &after
	return a
}

// Connected reports whether the app may act for the person.
func (a App) Connected() bool { return a.DisconnectedAt == nil }

// Allows reports whether a sign-in of that moment counts: one from before the
// person last disconnected the app does not.
func (a App) Allows(signedIn time.Time) bool {
	return a.SignInAfter == nil || signedIn.After(*a.SignInAfter)
}

// Grant is what a verified token says.
type Grant struct {
	User         identity.UserID
	Organization identity.OrganizationID
	Client       string
	SignedInAt   time.Time // when the person signed in; renewing the token keeps it
}

// Validate checks that the token says who and from where.
func (g Grant) Validate() error {
	if g.User.IsZero() || g.Organization.IsZero() || g.Client == "" {
		return errx.Validation("the token does not say whose it is")
	}
	return nil
}

// Access is who a valid token speaks for.
type Access struct {
	App    identity.ConnectedAppID
	Name   string
	Tenant identity.TenantID
	User   identity.UserID
}

// names of the apps Ahoy lets in, by the address each describes itself at.
var names = map[string]string{
	"https://claude.ai/oauth/mcp-oauth-client-metadata":   "Claude",
	"https://claude.ai/oauth/claude-code-client-metadata": "Claude Code",
	"https://chatgpt.com/oauth/client.json":               "ChatGPT",
	"https://chatgpt.com/oauth/codex/client.json":         "Codex",
}

const maxNameLen = 80

// NameOf is what people call an app. One Ahoy does not know goes by its host,
// which, unlike the name it gives itself, is verified.
func NameOf(client string) string {
	if name, ok := names[client]; ok {
		return name
	}
	name := client
	if u, err := url.Parse(client); err == nil && u.Host != "" {
		name = u.Host
	}
	r := []rune(strings.TrimSpace(name))
	return string(r[:min(maxNameLen, len(r))])
}

// ErrNotConnected is the one answer for a token that is malformed, expired, of
// another place, or of an app the person disconnected.
func ErrNotConnected() error { return errx.Unauthorized("this app is not connected") }
