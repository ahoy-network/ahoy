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
	"fmt"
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
	MaxWordLen = 200 // an id, or the name or title of a thread
	// PerMinute is how many notices one source may send.
	PerMinute = 60
)

const (
	// SecretPrefix starts the secret of a hook.
	SecretPrefix = "ahn_"
	secretBytes  = 32
)

// Source is a system that sends notices to a room. Whoever knows its address
// speaks as it, so the secret in it is never stored, only its hash.
type Source struct {
	ID         identity.NoticeSourceID
	Tenant     identity.TenantID
	Room       identity.RoomID
	Kind       Kind
	Name       string
	Hint       string // the last characters of the secret, to recognise it
	Hash       []byte
	CreatedBy  identity.UserID // who answers for it
	CreatedAt  time.Time
	LastUsedAt *time.Time
	SeenAt     *time.Time // when an app last asked for what to send, or a service with a recipe last sent something
	Tools      Tools      // of an app, as it says; see Offers

	// Of a hook that reads what comes with a recipe.
	Recipe  Written
	Events  []string // the chosen ones, by their id
	SignKey string   // shared with the service; it never leaves but when it is made
}

// View is a source as who manages the room sees it.
type View struct {
	Source
	By room.Named // who let it in
	// Silent says that who let it in is no longer in the room, so what it sends
	// is refused.
	Silent bool
	// Waiting is how many messages it has not sent yet.
	Waiting int
	// Agents are the ones that hear it, in the room now.
	Agents []LinkView
	// Pairing is of an app that has to be linked. It never has the code.
	Pairing Pairing
	// Settings says whether an app has what it needs of them.
	Settings Readiness
}

// Placed is a source and its room, for an administrator of the team.
type Placed struct {
	View
	// Place is nil for a private room that they are not in. Then the agents
	// that hear the source, and a recipe someone wrote, are left out too.
	Place *room.Room
	// Manages says that they manage that room.
	Manages bool
}

// Hidden leaves out what is only for who is in the room.
func (v View) Hidden() Placed {
	v.Agents = nil
	if v.Recipe.Own != "" {
		v.Recipe, v.Events = Written{}, nil
	}
	return Placed{View: v}
}

// Create is the input to let a system in.
type Create struct {
	Name string
	Kind Kind // empty means a hook

	Recipe  Written  // how to read what comes, for a hook
	Events  []string // empty for the usual ones of the recipe
	SignKey string   // when the service makes it
}

// Validate checks the input.
func (c Create) Validate() error {
	name := strings.TrimSpace(c.Name)
	if name == "" || len([]rune(name)) > MaxNameLen || strings.ContainsFunc(name, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return errx.Validation("name is required and at most 80 characters").WithDetail("field", "name")
	}
	if c.Kind != "" && c.Kind != KindHook && c.Kind != KindApp {
		return errx.Validation("kind must be hook or app").WithDetail("field", "kind")
	}
	if c.Recipe.None() {
		return nil
	}
	if c.Kind == KindApp {
		return errx.Validation("a recipe is for a hook: an app already says what each thing is").WithDetail("field", "recipe")
	}
	if c.SignKey != "" {
		if err := validSignKey(c.SignKey); err != nil {
			return err
		}
	}
	r, err := c.Recipe.Recipe()
	if err != nil || len(c.Events) == 0 {
		return err
	}
	_, err = r.choose(c.Events)
	return err
}

// Reads sets in s how to read what comes, with a key to share when it is ours.
func (c Create) Reads(s Source) (Source, error) {
	if c.Recipe.None() {
		return s, nil
	}
	r, err := c.Recipe.Recipe()
	if err != nil {
		return s, err
	}
	s.Recipe, s.Events = c.Recipe, r.Usual()
	if len(c.Events) > 0 {
		s.Events, err = r.choose(c.Events)
	} else if len(s.Events) == 0 {
		err = errx.Validation("choose at least one event").WithDetail("field", "events")
	}
	if err != nil || r.Signature == nil {
		return s, err
	}
	if s.SignKey = strings.TrimSpace(c.SignKey); r.Signature.Ours() {
		s.SignKey, err = SignKey()
	}
	return s, err
}

// Issued is a new source with the only copy of its secret.
type Issued struct {
	Source Source
	Secret string
	// SignKey is what to write in the service, when it is made here.
	SignKey string
}

// Send is a notice as it arrives.
type Send struct {
	Body []byte
	// Key is of the sender: with the same one again, nothing new is posted.
	Key string
	// Headers are the ones it came with, by their name in lowercase.
	Headers map[string]string
}

func (s Send) header(name string) string { return s.Headers[strings.ToLower(name)] }

// Validate checks the input.
func (s Send) Validate() error {
	if len(s.Key) > MaxKeyLen {
		return errx.Validation("Idempotency-Key must have at most 200 characters")
	}
	said := s.Said()
	for field, value := range map[string]string{"id": said.ID, "thread": said.Thread, "title": said.Title} {
		if len([]rune(value)) > MaxWordLen {
			return errx.Validation(field+" must have at most 200 characters").WithDetail("field", field)
		}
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
	return open + cut(text, message.MaxBodyLen-len(open)-len(end)) + end
}

// Said is what a JSON with a text says about itself. In any other, a field with
// one of these names is of its sender, and means nothing here.
type Said struct {
	ID     string // the one of the sender: with the same one again, nothing new is posted
	Thread string // the name of the thread it goes in
	Title  string // what the thread is about, for the message that begins it
}

// Said returns it, empty for what is not a JSON with a text.
func (s Send) Said() Said {
	var in struct {
		Text   string `json:"text"`
		ID     any    `json:"id"`
		Thread any    `json:"thread"`
		Title  any    `json:"title"`
	}
	from := json.NewDecoder(bytes.NewReader(s.Body))
	from.UseNumber()
	if from.Decode(&in) != nil || message.Clean(in.Text) == "" {
		return Said{}
	}
	return Said{ID: word(in.ID), Thread: word(in.Thread), Title: word(in.Title)}
}

// word is a text or a number in one line.
func word(v any) string {
	switch v := v.(type) {
	case string:
		return strings.Join(strings.Fields(strings.ReplaceAll(v, "\x00", "")), " ")
	case json.Number:
		return v.String()
	}
	return ""
}

// Titled is the text of the message that begins a thread with that title.
func Titled(title, text string) string {
	if title == "" {
		return text
	}
	return cut("**"+strings.ReplaceAll(title, "*", "")+"**\n"+text, message.MaxBodyLen)
}

func cut(text string, most int) string {
	if r := []rune(text); len(r) > most {
		return string(r[:most-1]) + "…"
	}
	return text
}

// NewClientKey is the client key of what came without a key of its sender.
func NewClientKey() string { return "notice-" + identity.NewMessageID().String() }

// ClientKeyFor is the client key of the message of a notice sent with that key
// by a source; empty without one.
func ClientKeyFor(id identity.NoticeSourceID, key string) string {
	if key == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(id.String() + "\n" + key))
	return "notice-" + hex.EncodeToString(sum[:16])
}

// NewSecret returns a secret for the tenant: ahn_<tenant>_<random>, or ahc_ for
// an app. The tenant only says where to look; the stored source says whose it is.
func NewSecret(kind Kind, tenant identity.TenantID) (string, error) {
	raw := make([]byte, secretBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", errx.Wrap(err, "generate notice secret", errx.TypeInternal)
	}
	return kind.prefix() + tenant.String() + "_" + base64.RawURLEncoding.EncodeToString(raw), nil
}

// ParseSecret returns the tenant a secret says it is from, and its hash.
func ParseSecret(kind Kind, secret string) (identity.TenantID, []byte, error) {
	rest, ok := strings.CutPrefix(secret, kind.prefix())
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

// KeyOf names a secret by its hash, to tell it from the next one.
func KeyOf(hash []byte) (identity.WorkspaceKeyID, error) {
	var id identity.WorkspaceKeyID
	if len(hash) < 16 {
		return id, errx.Internal("a hash is too short")
	}
	return id, id.Scan([16]byte(hash[:16]))
}

// HintOf is the part of a secret shown to recognise it.
func HintOf(secret string) string { return secret[max(0, len(secret)-4):] }

// ErrUnknown is the answer to an address that is malformed, unknown or removed,
// whichever it is.
func ErrUnknown() error { return errx.NotFound("nothing receives notices at this address") }

// ErrTooMany is the answer to a source that sends more than most in a minute.
func ErrTooMany(most int) error {
	err := errx.Business(fmt.Sprintf("too many messages: at most %d a minute", most))
	err.Code, err.HTTPStatus = "RATE_LIMITED", 429
	return err
}
