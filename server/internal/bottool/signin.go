package bottool

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/setting"
)

// SignIn is whether a person may let a bot in with their account, in a browser.
type SignIn string

// Ways to sign in.
const (
	SignInNone SignIn = ""
	SignInOpen SignIn = "open" // Ahoy introduces itself
	SignInApp  SignIn = "app"  // an administrator registers Ahoy there first
)

const (
	attemptTTL = 10 * time.Minute
	// renewBefore is how long before its end an access is renewed.
	renewBefore = 5 * time.Minute
	// renewClaim is how long whoever renews an access has it for itself. After a
	// failure it is how long until the next try.
	renewClaim = time.Minute
)

var (
	// ErrNoSignIn is the answer of a tool where nobody signs in.
	ErrNoSignIn = errors.New("it has no sign-in that Ahoy can use")
	// ErrOver is the answer about an access that cannot be renewed: the person has
	// to sign in again.
	ErrOver = errors.New("the access has ended")
)

// Realm is where people sign in to a tool.
type Realm struct {
	Issuer    string
	Authorize string
	Token     string
	Register  string // empty when an administrator has to do it
	Resource  string // what the access is for
	Scopes    []string
	Methods   []string // how an app shows its secret
	SaysWho   bool     // it names itself when the person comes back
}

// Host is where people sign in, for them.
func (r Realm) Host() string {
	at, err := url.Parse(r.Authorize)
	if err != nil {
		return ""
	}
	return at.Host
}

// App is what Ahoy is for a realm. It has a secret.
type App struct {
	Issuer string `json:"issuer,omitempty"` // the realm that knows it
	ID     string `json:"id"`
	Secret string `json:"secret,omitempty"`
	Method string `json:"method,omitempty"` // empty: whichever the realm takes
}

// Validate checks what an administrator wrote.
func (a App) Validate() error {
	bad := func(s string) bool {
		return len(s) > setting.MaxLineLen || strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) })
	}
	if a.ID == "" || bad(a.ID) {
		return errx.Validation("write the client ID as the service shows it").WithDetail("field", "id")
	}
	if bad(a.Secret) {
		return errx.Validation("write the client secret as the service shows it").WithDetail("field", "secret")
	}
	return nil
}

// Grant is the access that someone gave by signing in, with what renews it. All
// of it is secret.
type Grant struct {
	Access   string `json:"access"`
	Refresh  string `json:"refresh,omitempty"`
	Token    string `json:"token"` // the address that renews it
	Resource string `json:"resource"`
	App      App    `json:"app"`
	// At is when this access was given. A renewed one has another.
	At time.Time `json:"at"`
	// RenewAt is when to renew it. Zero is never.
	RenewAt time.Time `json:"renew_at,omitzero"`
	// Doubted is that the tool refused an access before its time. Another refusal,
	// once renewed, is believed.
	Doubted bool `json:"doubted,omitempty"`
}

// Lasting returns the grant with the time to renew it, given how long it lasts.
// Zero is that nobody said.
func (g Grant) Lasting(at time.Time, lasts time.Duration) Grant {
	g.At, g.RenewAt = at, time.Time{}
	if g.Refresh != "" && lasts > 0 {
		g.RenewAt = at.Add(max(lasts-renewBefore, lasts/2))
	}
	return g
}

// Due says whether it has to be renewed.
func (g *Grant) Due(at time.Time) bool {
	return g != nil && g.Refresh != "" && !g.RenewAt.IsZero() && !at.Before(g.RenewAt)
}

// Claimed returns the grant for whoever goes to renew it: many services take
// each renewal once.
func (g Grant) Claimed(at time.Time) Grant {
	g.RenewAt = at.Add(renewClaim)
	return g
}

// TakesSignIn says whether signing in is all that the tool needs.
func (o Offer) TakesSignIn() bool {
	for _, a := range o.Asks {
		if !a.Required || a.Default != "" {
			continue
		}
		for _, h := range o.Headers {
			if strings.Contains(h.Value, "{"+a.ID+"}") && !strings.EqualFold(h.Name, "Authorization") {
				return false
			}
		}
	}
	return true
}

// SignsIn says whether whoever is in charge of a bot may sign in now.
func (t Tool) SignsIn() bool {
	return t.SignIn == SignInOpen || t.SignIn == SignInApp && t.App != nil
}

// Attempt is someone on their way to sign in. Only the browser that began it has
// it, sealed, so nobody finishes that of another.
type Attempt struct {
	State    string               `json:"state"`
	Verifier string               `json:"verifier"`
	Tenant   identity.TenantID    `json:"tenant"`
	User     identity.UserID      `json:"user"`
	Bot      identity.WorkspaceID `json:"bot"`
	Tool     identity.BotToolID   `json:"tool"`
	Issuer   string               `json:"issuer"`
	SaysWho  bool                 `json:"says_who"`
	Token    string               `json:"token"`
	Resource string               `json:"resource"`
	App      App                  `json:"app"`
	Mode     Mode                 `json:"mode,omitempty"` // what the bot may do, as Connect
	EndsAt   time.Time            `json:"ends_at"`
}

// Begin returns the attempt, and where the browser goes.
func Begin(r Realm, app App, redirect string, at time.Time) (Attempt, string, error) {
	page, err := url.Parse(r.Authorize)
	if err != nil {
		return Attempt{}, "", errx.Wrap(err, "read the address to sign in", errx.TypeExternal)
	}
	a := Attempt{State: rand.Text(), Verifier: rand.Text() + rand.Text(), Issuer: r.Issuer, SaysWho: r.SaysWho, Token: r.Token, Resource: r.Resource, App: app, EndsAt: at.Add(attemptTTL)}
	if a.App.Method == "" && a.App.Secret != "" {
		a.App.Method = r.method()
	}
	sum := sha256.Sum256([]byte(a.Verifier))
	q := page.Query()
	for name, value := range map[string]string{
		"response_type": "code", "client_id": app.ID, "redirect_uri": redirect, "state": a.State, "resource": r.Resource,
		"code_challenge": base64.RawURLEncoding.EncodeToString(sum[:]), "code_challenge_method": "S256",
	} {
		q.Set(name, value)
	}
	if len(r.Scopes) > 0 {
		q.Set("scope", strings.Join(r.Scopes, " "))
	}
	page.RawQuery = q.Encode()
	return a, page.String(), nil
}

// How an app shows its secret.
const (
	MethodNone  = "none"
	MethodPost  = "client_secret_post"
	MethodBasic = "client_secret_basic"
)

func (r Realm) method() string {
	if slices.Contains(r.Methods, MethodBasic) && !slices.Contains(r.Methods, MethodPost) {
		return MethodBasic
	}
	return MethodPost
}

// Return is what the browser brings back.
type Return struct {
	State, Code, Issuer string
}

// Check refuses what does not come from where the attempt went.
func (a Attempt) Check(r Return, at time.Time) error {
	switch {
	case a.State == "" || r.State != a.State || !at.Before(a.EndsAt):
		return errx.Validation("this sign-in has expired; try again")
	case r.Issuer != "" && r.Issuer != a.Issuer, r.Issuer == "" && a.SaysWho:
		return errx.Validation("the answer does not come from where you signed in")
	case r.Code == "":
		return errx.Validation("the answer has no code")
	}
	return nil
}

// Enter returns the connection with the access of someone who signed in, in
// place of any key.
func (c Connection) Enter(o Offer, by identity.UserID, g Grant, m Mode, at time.Time) Connection {
	c = c.ruled(m)
	values := map[string]string{}
	for _, a := range o.Asks {
		if v := c.Values[a.ID]; v != "" && a.Type != setting.Secret {
			values[a.ID] = v
		}
	}
	c.Values, c.Grant, c.KeyBy = values, &g, by
	c.State, c.Count, c.UpdatedAt = StateUntried, 0, at
	return c
}
