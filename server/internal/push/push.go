// Package push is the notices that reach the phone or the computer of a person
// while they are not looking at Ahoy. A notice says who and where, never what a
// message says: it is shown on a locked screen.
package push

import (
	"crypto/ecdh"
	"crypto/sha256"
	"encoding/base64"
	"net/url"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Limits.
const (
	MaxNameLen     = 80
	MaxEndpointLen = 2048
	MaxDevices     = 20 // of a person; the one opened longest ago goes

	// Wait is how long a notice waits for the person to read it by themselves.
	Wait = 10 * time.Second
	// Lasts is for how long a notice that could not be sent is tried again.
	Lasts = time.Hour
	// Idle is how long a device gets notices without opening Ahoy on it.
	Idle = 30 * 24 * time.Hour
	// Forgotten is how long a device is kept without opening Ahoy on it.
	Forgotten = 90 * 24 * time.Hour

	authBytes = 16
)

// Device is a browser, or Ahoy installed from one, where a person asked for
// notices. It gets those of every team of theirs.
type Device struct {
	ID      identity.PushDeviceID
	Tenant  identity.TenantID // the team they turned it on from; it limits nothing
	User    identity.UserID
	Session identity.SessionID // signing out of it turns it off
	Name    string
	Address
	CreatedAt time.Time
	SeenAt    time.Time // when Ahoy was last opened there
}

// Address is how to reach a device. Whoever has it can write to the device, so
// it is a secret: it is stored sealed and no event or log has it.
type Address struct {
	Endpoint string // of the push service of the browser
	P256dh   string // the public key of the browser
	Auth     string
}

// Hash finds an address without opening it.
func (a Address) Hash() []byte {
	sum := sha256.Sum256([]byte(a.Endpoint))
	return sum[:]
}

// Validate checks the address. The browser gives it, so it could be anything:
// this server only calls the services of the known browsers.
func (a Address) Validate() error {
	u, err := url.Parse(a.Endpoint)
	if err != nil || len(a.Endpoint) > MaxEndpointLen || u.Scheme != "https" || u.User != nil || u.Port() != "" || !knownService(u.Hostname()) {
		return errx.Validation("this browser uses a service for notices that Ahoy does not know").WithDetail("field", "endpoint")
	}
	key, err := decode(a.P256dh)
	if err == nil {
		_, err = ecdh.P256().NewPublicKey(key)
	}
	if err != nil {
		return errx.Validation("p256dh must be a public key").WithDetail("field", "p256dh")
	}
	if secret, err := decode(a.Auth); err != nil || len(secret) != authBytes {
		return errx.Validation("auth must have 16 bytes").WithDetail("field", "auth")
	}
	return nil
}

func decode(s string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
}

func knownService(host string) bool {
	if host == "fcm.googleapis.com" { // Chrome, Edge on Android and others
		return true
	}
	for _, domain := range []string{".push.apple.com", ".push.services.mozilla.com", ".notify.windows.com"} {
		if strings.HasSuffix(host, domain) {
			return true
		}
	}
	return false
}

// Register is the input to get notices on a device.
type Register struct {
	Name string
	Address
}

// Validate checks the input.
func (r Register) Validate() error {
	if name := strings.TrimSpace(r.Name); name == "" || len([]rune(name)) > MaxNameLen {
		return errx.Validation("name is required and at most 80 characters").WithDetail("field", "name")
	}
	return r.Address.Validate()
}

// Preferences are what a person wants to be told of in a team.
type Preferences struct {
	Direct   bool // direct messages
	Mentions bool // and answers to what they said
	Waiting  bool // what waits for their decision
}

// Everything is what someone who chose nothing is told of.
func Everything() Preferences { return Preferences{Direct: true, Mentions: true, Waiting: true} }

// Kind says why a person is told.
type Kind string

// Kinds.
const (
	KindDirect   Kind = "direct"
	KindMention  Kind = "mention"
	KindReply    Kind = "reply"
	KindDraft    Kind = "draft"    // an agent left something to send
	KindApproval Kind = "approval" // a message to an agent waits
	KindProposal Kind = "proposal" // a change to a context waits
	KindCall     Kind = "call"     // an agent asked to use a connector
	KindTool     Kind = "tool"     // a bot asked to use one of its tools
	KindHands    Kind = "hands"    // a bot needs the person to do something in its screen
)

// Wants reports whether the person is told of that.
func (p Preferences) Wants(k Kind) bool {
	switch k {
	case KindDirect:
		return p.Direct
	case KindMention, KindReply:
		return p.Mentions
	case KindDraft, KindApproval, KindProposal, KindCall, KindTool, KindHands:
		return p.Waiting
	}
	return false
}

// Notice is something to tell a person on one device, once it is DueAt. What it
// says is written when it is sent, from how things are then.
type Notice struct {
	ID        identity.PushNoticeID
	Tenant    identity.TenantID // where it happened
	Device    identity.PushDeviceID
	User      identity.UserID
	Kind      Kind
	Room      identity.RoomID
	Subject   string // the id of the message, draft, inbox item, proposal or call
	CreatedAt time.Time
	DueAt     time.Time
	Attempts  int
}

// Taken is a notice that somebody is sending, and where to.
type Taken struct {
	Notice Notice
	Device Device
}

// Again returns when to try a notice that could not be sent; false once it is
// old news.
func (n Notice) Again(now time.Time) (time.Time, bool) {
	next := now.Add(10 * time.Second << min(n.Attempts, 6))
	return next, next.Before(n.CreatedAt.Add(Lasts))
}

// Waits is something that waits for the decision of a person.
type Waits struct {
	Kind    Kind
	User    identity.UserID
	Room    identity.RoomID
	Subject string
	At      time.Time
}

// Unknown is what Text.Pending says when it could not be counted.
const Unknown = -1

// Text is what a device shows.
type Text struct {
	Title string
	Body  string
	URL   string // what opens when it is touched
	Tag   string // a notice takes the place of the one with the same tag
	// Pending is what the person has not read or decided, in every team of
	// theirs. It is the number on the icon of Ahoy, which stays as it was when
	// this is Unknown.
	Pending int
}

// Overview is what a person has in their settings.
type Overview struct {
	PublicKey   string // what a browser needs to accept notices of this server
	Preferences Preferences
	Devices     []Device // the last one opened first
}

// ErrGone is the answer of a push service for a device that no longer wants
// notices.
func ErrGone() error { return errx.NotFound("this device no longer gets notices") }
