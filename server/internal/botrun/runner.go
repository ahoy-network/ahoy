// Package botrun is the running of bots: how each one has to be, and the runner
// that makes it so. Ahoy gives no orders, which could be lost: it keeps what is
// wanted, and a runner, on a machine of the bots, asks for it and tells how it
// went. Nothing here knows what a runner runs them with.
package botrun

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// SilentAfter is how long a runner may say nothing and still count as there. It
// asks again well within it.
const SilentAfter = 75 * time.Second

// MaxNameLen is the longest name of a runner, and of its version.
const MaxNameLen = 80

const (
	// SecretPrefix starts the credential of every runner.
	SecretPrefix = "ahr_"
	secretBytes  = 32
)

// Runner is the program that runs bots of a team on a machine. A team may have
// several, and each bot runs with one. The secret is never stored, only its
// hash.
type Runner struct {
	ID        identity.BotRunnerID
	Tenant    identity.TenantID
	By        identity.UserID // who let it in
	Name      string
	Hint      string // the last characters of the secret, to recognise it
	Hash      []byte
	CreatedAt time.Time
	SeenAt    *time.Time
	Machine   Machine
}

// Machine is what a runner says of where it runs.
type Machine struct {
	Version  string // of the program
	MemoryMB int
	CPUs     int
}

// Validate implements the input contract.
func (m Machine) Validate() error {
	if len([]rune(m.Version)) > MaxNameLen || m.MemoryMB < 0 || m.CPUs < 0 {
		return errx.Validation("what the runner says of its machine is not valid")
	}
	return nil
}

// State is whether the runner is there at that moment.
func (r Runner) State(now time.Time) RunnerState {
	switch {
	case r.ID.IsZero():
		return RunnerNone
	case r.SeenAt == nil || now.Sub(*r.SeenAt) > SilentAfter:
		return RunnerSilent
	default:
		return RunnerOnline
	}
}

// Of returns the runner a bot runs with, out of those of its team: its own or,
// when it has none, the only one there is. Without either it is a zero one, and
// the state says why.
func Of(r Run, all []Runner, now time.Time) (Runner, RunnerState) {
	for _, x := range all {
		if x.ID == r.Runner {
			return x, x.State(now)
		}
	}
	switch len(all) {
	case 0:
		return Runner{}, RunnerNone
	case 1:
		return all[0], all[0].State(now)
	default:
		return Runner{}, RunnerUnchosen
	}
}

// Name is the input to let a runner in, and to call it something else.
type Name struct{ Name string }

// Validate implements the input contract.
func (n Name) Validate() error {
	name := strings.TrimSpace(n.Name)
	if name == "" || len([]rune(name)) > MaxNameLen {
		return errx.Validation("name is required and at most 80 characters").WithDetail("field", "name")
	}
	return nil
}

// ErrNoRunner is the answer for a runner the team does not have.
func ErrNoRunner() error { return errx.NotFound("machine not found") }

// Issued is a runner with the only copy of its secret.
type Issued struct {
	Runner Runner
	Secret string
}

// NewSecret returns a secret for the tenant: ahr_<tenant>_<random>. The tenant
// only says where to look; the stored runner says whose it is.
func NewSecret(tenant identity.TenantID) (string, error) {
	raw := make([]byte, secretBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", errx.Wrap(err, "generate runner secret", errx.TypeInternal)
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

// ErrInvalidSecret is the one answer for a secret that is malformed, unknown,
// replaced or of a runner that was taken out.
func ErrInvalidSecret() error { return errx.Unauthorized("invalid runner key") }
