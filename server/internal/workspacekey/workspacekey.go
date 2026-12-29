// Package workspacekey is the keys an agent connects with. A key belongs to one
// workspace, so it is the agent: whoever holds it writes as that workspace,
// for its owner. It carries no permission of its own.
package workspacekey

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// MaxNameLen is the longest name of a key.
const MaxNameLen = 80

const (
	// SecretPrefix starts the secret of every key.
	SecretPrefix = "ahk_"
	secretBytes  = 32
)

// Key is a key of a workspace. The secret is never stored, only its hash.
type Key struct {
	ID         identity.WorkspaceKeyID
	Tenant     identity.TenantID
	Workspace  identity.WorkspaceID
	Owner      identity.UserID // of the workspace
	Name       string
	Hint       string // the last characters of the secret, to recognise the key
	Hash       []byte
	Share      Share
	CreatedAt  time.Time
	LastUsedAt *time.Time
	RevokedAt  *time.Time
}

// Revoked reports whether the key no longer opens anything.
func (k Key) Revoked() bool { return k.RevokedAt != nil }

// Share is which environment of a bot a key is for: its number, from 1, of how
// many, and how many conversations each has at once. It is zero for an agent
// that is not shared out.
type Share struct {
	Place  int
	Places int
	AtOnce int
}

// Create is the input to make a key.
type Create struct {
	Name  string
	Share Share
}

// Validate checks the input.
func (c Create) Validate() error {
	name := strings.TrimSpace(c.Name)
	if name == "" || len([]rune(name)) > MaxNameLen {
		return errx.Validation("name is required and at most 80 characters").WithDetail("field", "name")
	}
	if s := c.Share; s != (Share{}) && (s.Place < 1 || s.Place > s.Places || s.AtOnce < 1) {
		return errx.Validation("a key is for one of the environments there are").WithDetail("field", "share")
	}
	return nil
}

// Issued is a new key with the only copy of its secret.
type Issued struct {
	Key    Key
	Secret string
}

// Access is who a valid secret speaks for.
type Access struct {
	Key       identity.WorkspaceKeyID
	Name      string
	Tenant    identity.TenantID
	Workspace identity.WorkspaceID
	Owner     identity.UserID
	Share     Share
}

// NewSecret returns a secret for the tenant: ahk_<tenant>_<random>. The tenant
// only says where to look; the stored key says whose it is.
func NewSecret(tenant identity.TenantID) (string, error) {
	raw := make([]byte, secretBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", errx.Wrap(err, "generate key secret", errx.TypeInternal)
	}
	return SecretPrefix + tenant.String() + "_" + base64.RawURLEncoding.EncodeToString(raw), nil
}

// ParseSecret returns the tenant a secret says it is from, and its hash.
func ParseSecret(secret string) (identity.TenantID, []byte, error) {
	rest, ok := strings.CutPrefix(secret, SecretPrefix)
	if !ok {
		return identity.TenantID{}, nil, errInvalid()
	}
	raw, random, ok := strings.Cut(rest, "_")
	if !ok || len(random) != base64.RawURLEncoding.EncodedLen(secretBytes) {
		return identity.TenantID{}, nil, errInvalid()
	}
	tenant, err := identity.ParseTenantID(raw)
	if err != nil {
		return identity.TenantID{}, nil, errInvalid()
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
func HintOf(secret string) string {
	r := []rune(secret)
	return string(r[max(0, len(r)-4):])
}

func errInvalid() error { return errx.Unauthorized("invalid workspace key") }
