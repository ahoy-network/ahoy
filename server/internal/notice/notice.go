// Package notice is what other systems say in a room: each one has an address
// of its own, and what it sends there is posted in its name. Behind it there
// is a person, who let it in: it says nothing where they no longer may.
package notice

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// Limits.
const (
	MaxNameLen = 80
	MaxKeyLen  = 200
	// PerMinute is how many notices one source may send.
	PerMinute = 60
)

const (
	// SecretPrefix starts the secret of every source.
	SecretPrefix = "ahn_"
	secretBytes  = 32
)

// Source is a system that sends notices to a room. Whoever knows its address
// speaks as it, so the secret in it is never stored, only its hash.
type Source struct {
	ID         identity.NoticeSourceID
	Tenant     identity.TenantID
	Room       identity.RoomID
	Name       string
	Hint       string // the last characters of the secret, to recognise it
	Hash       []byte
	CreatedBy  identity.UserID
	CreatedAt  time.Time
	LastUsedAt *time.Time
}

// View is a source as who manages the room sees it.
type View struct {
	Source
	By room.Named // who let it in
	// Silent says that who let it in is no longer in the room, so what it sends
	// is refused.
	Silent bool
}

// Create is the input to let a system in.
type Create struct{ Name string }

// Validate checks the input.
func (c Create) Validate() error {
	name := strings.TrimSpace(c.Name)
	if name == "" || len([]rune(name)) > MaxNameLen || strings.ContainsFunc(name, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return errx.Validation("name is required and at most 80 characters").WithDetail("field", "name")
	}
	return nil
}

// Issued is a new source with the only copy of its secret.
type Issued struct {
	Source Source
	Secret string
}

// Send is a notice as it arrives.
type Send struct {
	Body []byte
	// Key is of the sender: with the same one again, nothing new is posted.
	Key string
}

// Validate checks the input.
func (s Send) Validate() error {
	if len(s.Key) > MaxKeyLen {
		return errx.Validation("Idempotency-Key must have at most 200 characters")
	}
	if s.Text() == "" {
		return errx.Validation(`send {"text": "..."}, any other JSON, or plain text`)
	}
	return nil
}

const (
	fence    = "```json\n"
	fenceEnd = "\n```"
)

// Text is what is posted: the text of a JSON object that has one, any other
// JSON as a block of code, or the body when it is not JSON. A longer one is cut.
func (s Send) Text() string {
	var said struct {
		Text string `json:"text"`
	}
	var pretty bytes.Buffer
	text, open, end := "", "", ""
	switch {
	case json.Unmarshal(s.Body, &said) == nil && message.Clean(said.Text) != "":
		text = said.Text
	case json.Indent(&pretty, s.Body, "", "  ") == nil:
		text, open, end = pretty.String(), fence, fenceEnd
	case utf8.Valid(s.Body):
		text = string(s.Body)
	}
	text = message.Clean(strings.ReplaceAll(text, "\x00", ""))
	room := message.MaxBodyLen - len(open) - len(end)
	if r := []rune(text); len(r) > room {
		text = string(r[:room-1]) + "…"
	}
	return open + text + end
}

// ClientKeyFor is the client key of the message of a notice sent with that key
// by a source; empty without one.
func ClientKeyFor(id identity.NoticeSourceID, key string) string {
	if key == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(id.String() + "\n" + key))
	return "notice-" + hex.EncodeToString(sum[:16])
}

// NewSecret returns a secret for the tenant: ahn_<tenant>_<random>. The tenant
// only says where to look; the stored source says whose it is.
func NewSecret(tenant identity.TenantID) (string, error) {
	raw := make([]byte, secretBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", errx.Wrap(err, "generate notice secret", errx.TypeInternal)
	}
	return SecretPrefix + tenant.String() + "_" + base64.RawURLEncoding.EncodeToString(raw), nil
}

// ParseSecret returns the tenant a secret says it is from, and its hash.
func ParseSecret(secret string) (identity.TenantID, []byte, error) {
	rest, ok := strings.CutPrefix(secret, SecretPrefix)
	raw, random, both := strings.Cut(rest, "_")
	if !ok || !both || len(random) != base64.RawURLEncoding.EncodedLen(secretBytes) {
		return identity.TenantID{}, nil, ErrUnknown()
	}
	tenant, err := identity.ParseTenantID(raw)
	if err != nil {
		return identity.TenantID{}, nil, ErrUnknown()
	}
	return tenant, HashOf(secret), nil
}

// HashOf is what is stored of a secret. It has 256 bits of randomness, so a
// fast hash is enough.
func HashOf(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}

// HintOf is the part of a secret shown to recognise it.
func HintOf(secret string) string { return secret[max(0, len(secret)-4):] }

// ErrUnknown is the answer to an address that is malformed, unknown or removed,
// whichever it is.
func ErrUnknown() error { return errx.NotFound("nothing receives notices at this address") }

// ErrTooMany is the answer to a source that sends more than PerMinute.
func ErrTooMany() error {
	err := errx.Business("too many notices: at most 60 a minute")
	err.Code, err.HTTPStatus = "RATE_LIMITED", 429
	return err
}
