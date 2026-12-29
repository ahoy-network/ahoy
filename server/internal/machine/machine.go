// Package machine is the computers a person signed in from with the ahoy
// program. The credential of a machine says who the person is, in every team of
// theirs, and nothing about what they may do, which is asked again on every use.
package machine

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// MaxNameLen is the longest name of a machine.
const MaxNameLen = 80

// SecretPrefix starts the credential of every machine.
const SecretPrefix = "ahm_"

const secretBytes = 32

// Machine is a computer where a person is signed in. The secret is never
// stored, only its hash.
type Machine struct {
	ID         identity.MachineID
	Tenant     identity.TenantID // the team they signed in to; it limits nothing
	User       identity.UserID
	Only       identity.TenantID // the one team it serves; zero for every team of the person
	Name       string
	Hint       string // the last characters of the secret, to recognise it
	Hash       []byte
	CreatedAt  time.Time
	LastUsedAt *time.Time
	RevokedAt  *time.Time
}

// Revoked reports whether the person is no longer signed in there.
func (m Machine) Revoked() bool { return m.RevokedAt != nil }

// SignIn is the input to sign a person in on a machine.
type SignIn struct{ Name string }

// Validate checks the input.
func (s SignIn) Validate() error {
	name := strings.TrimSpace(s.Name)
	if name == "" || len([]rune(name)) > MaxNameLen {
		return errx.Validation("name is required and at most 80 characters").WithDetail("field", "name")
	}
	return nil
}

// Issued is a new machine with the only copy of its secret.
type Issued struct {
	Machine Machine
	Secret  string
}

// Access is who a valid secret speaks for. The person may be in several teams,
// or no longer in the one they signed in to.
type Access struct {
	Machine identity.MachineID
	Name    string
	User    identity.UserID
	// Only is the one team the person limited the machine to, if they did.
	Only identity.TenantID
}

// NewSecret returns a secret for the tenant: ahm_<tenant>_<random>. The tenant
// only says where to look; the stored machine says whose it is.
func NewSecret(tenant identity.TenantID) (string, error) {
	raw := make([]byte, secretBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", errx.Wrap(err, "generate machine secret", errx.TypeInternal)
	}
	return SecretPrefix + tenant.String() + "_" + base64.RawURLEncoding.EncodeToString(raw), nil
}

// ParseSecret returns the tenant a secret says it is from, and its hash.
func ParseSecret(secret string) (identity.TenantID, []byte, error) {
	rest, ok := strings.CutPrefix(secret, SecretPrefix)
	if !ok {
		return identity.TenantID{}, nil, ErrInvalidSecret()
	}
	raw, random, ok := strings.Cut(rest, "_")
	if !ok || len(random) != base64.RawURLEncoding.EncodedLen(secretBytes) {
		return identity.TenantID{}, nil, ErrInvalidSecret()
	}
	tenant, err := identity.ParseTenantID(raw)
	if err != nil {
		return identity.TenantID{}, nil, ErrInvalidSecret()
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

// ErrInvalidSecret is the one answer for a secret that is malformed, unknown
// or revoked.
func ErrInvalidSecret() error { return errx.Unauthorized("this machine is not signed in") }
