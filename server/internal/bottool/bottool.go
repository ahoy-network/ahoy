// Package bottool is what the bots of a team may be given to use besides Ahoy:
// MCP servers with an address on the web. An administrator says which ones there
// are, and whoever is in charge of a bot connects it to them with their access.
//
// The bot calls those addresses, from where it runs, and tells how it went. This
// server only does to sign someone in, and to renew that access.
package bottool

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"net/url"
	"reflect"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/setting"
)

// Limits.
const (
	MaxTools       = 100 // of a team
	MaxConnections = 20  // of a bot
	// MaxCount is the most tools that a bot is believed to have found in one.
	MaxCount = 10000
)

// Tool is one MCP server that the team has. It never changes: another version of
// it takes its place by being removed and added again.
type Tool struct {
	ID     identity.BotToolID
	Tenant identity.TenantID
	Offer
	// Reviewed is that it came with Ahoy, instead of from someone's file.
	Reviewed bool
	SignIn   SignIn
	SignInAt string // the host where people sign in, which may not be its own
	App      *App   // what an administrator registered, for SignInApp
	AddedBy  identity.UserID
	AddedAt  time.Time
}

// Offer is what the description of an MCP server says.
type Offer struct {
	Name    string // the one it has in the registry, such as app.linear/linear
	Title   string
	About   string
	Address string
	Headers []Header
	Asks    []setting.Spec
}

// Header is what goes with each request. Its value has the asks between braces.
type Header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Host is where it is, for people.
func (o Offer) Host() string {
	at, err := url.Parse(o.Address)
	if err != nil {
		return ""
	}
	return at.Host
}

// Fill returns the headers with values in them. One that needs a value that is
// not there is left out.
func (o Offer) Fill(values map[string]string) map[string]string {
	out := map[string]string{}
	for _, h := range o.Headers {
		value, whole := h.Value, true
		for _, a := range o.Asks {
			hole := "{" + a.ID + "}"
			if !strings.Contains(h.Value, hole) {
				continue
			}
			given := values[a.ID]
			if given == "" {
				given = string(a.Default)
			}
			if given == "" {
				whole = false
				break
			}
			value = strings.ReplaceAll(value, hole, given)
		}
		if !whole {
			continue
		}
		// Many describe this one without saying that the key goes after a word.
		if strings.EqualFold(h.Name, "Authorization") && !strings.Contains(value, " ") {
			value = "Bearer " + value
		}
		out[h.Name] = value
	}
	return out
}

// State is how it went the last time the bot tried.
type State string

// States.
const (
	StateUntried     State = ""
	StateOK          State = "ok"
	StateDenied      State = "denied" // it does not take the access
	StateUnreachable State = "unreachable"
	// StateOutdated is that the bot runs an `ahoy` from before there were rules, so
	// it is not given a tool that has them.
	StateOutdated State = "outdated"
)

// Connection is a tool in a bot, with the access it uses.
type Connection struct {
	Tenant identity.TenantID
	Bot    identity.WorkspaceID
	Tool   identity.BotToolID
	Values map[string]string
	// Grant is there when someone signed in, instead of writing a key.
	Grant *Grant
	// KeyBy is who wrote the secrets in Values or signed in, if anyone did.
	KeyBy identity.UserID
	State State
	Count int // the tools that the bot found in it
	// Rules say what the bot may do with it, and Actions what the bot found that it
	// can do.
	Rules   Rules
	Actions []Action
	// UpdatedAt is when it was connected, or its access changed. It says which
	// access a state is about.
	UpdatedAt time.Time
}

// Connect is the access someone gives to a bot. A value that is not named stays
// as it was, and nil takes it away.
type Connect struct {
	Values map[string]*string
	Mode   Mode // empty leaves the one it has, or ModeAsk
}

// Validate checks the input.
func (c Connect) Validate() error {
	if len(c.Values) > setting.MaxSpecs {
		return errx.Validation("there are too many values")
	}
	if c.Mode == "" {
		return nil
	}
	return c.Mode.Validate()
}

// Take returns the connection with what by wrote. A key takes the place of the
// access of someone who signed in.
func (c Connection) Take(o Offer, by identity.UserID, input Connect, at time.Time) (Connection, error) {
	next := c.ruled(input.Mode)
	next.Values = map[string]string{}
	for _, a := range o.Asks {
		if given := input.Values[a.ID]; a.Type == setting.Secret && given != nil && *given != "" {
			next.Grant = nil
		}
	}
	known := map[string]bool{}
	for _, a := range o.Asks {
		known[a.ID] = true
		value := c.Values[a.ID]
		if given, said := input.Values[a.ID]; said {
			var err error
			if value, _, err = a.Take(given); err != nil {
				return c, err
			}
			if a.Type == setting.Secret && value != "" {
				next.KeyBy = by
			}
		}
		if value == "" && a.Default == "" && a.Required && (next.Grant == nil || a.Type != setting.Secret) {
			return c, errx.Validation(a.Name+" is required").WithDetail("field", a.ID)
		}
		if value != "" {
			next.Values[a.ID] = value
		}
	}
	for id := range input.Values {
		if !known[id] {
			return c, errx.Validation("it does not ask for " + id)
		}
	}
	if next.Grant == nil && !next.keyed(o) {
		next.KeyBy = identity.UserID{}
	}
	next.State, next.Count, next.UpdatedAt = StateUntried, 0, at
	return next, nil
}

// ruled returns the connection with a mode, if there is one.
func (c Connection) ruled(m Mode) Connection {
	if m != "" {
		c.Rules.Mode = m
	}
	return c
}

func (c Connection) keyed(o Offer) bool {
	for _, a := range o.Asks {
		if a.Type == setting.Secret && c.Values[a.ID] != "" {
			return true
		}
	}
	return false
}

// View is a tool of the team as whoever is in charge of a bot sees it. Connected
// is nil when the bot does not have it.
type View struct {
	Tool
	Connected *Connection
}

// Fields returns what it asks for, with what the bot has. Secrets are left out.
func (v View) Fields() []setting.Field {
	out := make([]setting.Field, len(v.Asks))
	for i, a := range v.Asks {
		value := ""
		if v.Connected != nil {
			value = v.Connected.Values[a.ID]
		}
		out[i] = a.Show(value, value != "")
	}
	return out
}

// Used is a tool of the team with the bots that have it.
type Used struct {
	Tool
	Bots []string // their names
}

// Access is what the program of a bot needs to use a tool. It has secrets.
type Access struct {
	Tool    identity.BotToolID
	Title   string
	Address string
	Headers map[string]string
	// At says which access it is, in the reports about it.
	At time.Time
	// Fresh is when it was last renewed, if it is. That changes the headers and
	// nothing else.
	Fresh time.Time
	Rules Allowed
}

// Access returns what the bot needs to use it.
func (c Connection) Access(t Tool) Access {
	out := Access{Tool: t.ID, Title: t.Title, Address: t.Address, Headers: t.Fill(c.Values), At: c.UpdatedAt, Rules: c.Rules.Allowed(t)}
	if c.Grant != nil {
		maps.DeleteFunc(out.Headers, func(name, _ string) bool { return strings.EqualFold(name, "Authorization") })
		out.Headers["Authorization"], out.Fresh = "Bearer "+c.Grant.Access, c.Grant.At
	}
	return out
}

// Kit is everything that a bot has.
type Kit struct {
	Items []Access
	// Calls are the requests that were decided, for the bot to go on with.
	Calls []Call
	// News is that an access was found to have ended just now, or that the bot
	// cannot be given one of its tools.
	News bool
}

// Mark changes whenever something in the kit does.
func (k Kit) Mark() string {
	sum := sha256.New()
	for _, a := range k.Items {
		_, _ = fmt.Fprintf(sum, "%s %d %d %v\n", a.Tool, a.At.UnixMicro(), a.Fresh.UnixMicro(), a.Rules) // maps are printed in order
	}
	for _, c := range k.Calls {
		_, _ = fmt.Fprintf(sum, "%s %s\n", c.ID, c.State)
	}
	return hex.EncodeToString(sum.Sum(nil)[:12])
}

// Report is what a bot tells of a tool it tried.
type Report struct {
	Tool  identity.BotToolID
	At    time.Time // of the access it used
	Fresh time.Time // the same, of one that is renewed
	State State
	Count int
	// Actions is what it can do; nil when the bot does not say.
	Actions []Action
}

// Validate checks the report.
func (r Report) Validate() error {
	switch r.State {
	case StateOK, StateDenied, StateUnreachable:
	default:
		return errx.Validation("state must be ok, denied or unreachable")
	}
	if r.Count < 0 || r.Count > MaxCount {
		return errx.Validation("tools is not a number of tools")
	}
	if len(r.Actions) > MaxActions {
		return errx.Validation("there are too many actions")
	}
	for _, a := range r.Actions {
		if !validAction(a.Name) || len(a.Title) > 2*MaxActionLen {
			return errx.Validation("an action has a name, and it is short")
		}
	}
	return nil
}

// Note returns the connection with what a bot told, and whether that is news. A
// report about another access is not.
func (c Connection) Note(r Report, at time.Time) (Connection, bool) {
	if !c.UpdatedAt.Equal(r.At) || c.Grant != nil && !c.Grant.At.Equal(r.Fresh) {
		return c, false
	}
	if c.Grant != nil {
		g := *c.Grant
		switch {
		case r.State == StateDenied && g.Refresh != "" && !g.Doubted:
			// It may have ended before its time, so it is renewed before anyone is
			// asked to sign in again.
			g.Doubted, g.RenewAt = true, at
			c.Grant = &g
			return c, true
		case r.State == StateOK && g.Doubted:
			g.Doubted = false
			c.Grant = &g
			return c.found(r), true
		}
	}
	if r.State != StateOK {
		r.Count = c.Count
	}
	next := c.found(r)
	return next, c.State != next.State || c.Count != next.Count || !reflect.DeepEqual(c.Actions, next.Actions)
}

func (c Connection) found(r Report) Connection {
	c.State, c.Count = r.State, r.Count
	if r.State == StateOK && r.Actions != nil {
		c.Actions = r.Actions
	}
	return c
}

// NotFound is the answer about a tool that the team, or the bot, does not have.
func NotFound() error { return errx.NotFound("tool not found") }
