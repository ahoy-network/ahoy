// Package person is the team directory: who can be mentioned and invited. The
// identity provider owns the email and gives the name a person starts with; the
// handle and the profile are Ahoy's and belong to the person.
package person

import (
	"regexp"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// MaxHandleLen is the longest handle allowed.
const MaxHandleLen = 40

var (
	handlePattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$`)
	notHandle     = regexp.MustCompile(`[^a-z0-9]+`)
)

// reserved handles would be ambiguous in a mention or in a URL.
var reserved = map[string]bool{
	"all": true, "channel": true, "everyone": true, "here": true, "me": true, "room": true, "team": true,
}

// Reserved reports whether nobody may be called that, a bot included.
func Reserved(handle string) bool { return reserved[handle] }

// Person is someone who signed in to the team at least once.
type Person struct {
	Tenant        identity.TenantID
	User          identity.UserID
	Organization  identity.OrganizationID
	Handle        string
	Profile              // the name may be empty when iamkit does not tell it
	NameChosen    bool   // the person wrote the name, so signing in keeps it
	Email         string // may be empty
	CreatedAt     time.Time
	LastSeenAt    time.Time // last sign-in
	HereAt        time.Time // when they last had Ahoy in front of them; zero when it is not known
	HidesPresence bool      // nobody sees whether they are here, and they do not see it of others
	Away          bool      // they left the team: only what they said still names them
}

// SignIn is what is known about someone who just signed in. Empty Name or
// Email mean unknown, and keep the stored value.
type SignIn struct {
	Tenant       identity.TenantID
	User         identity.UserID
	Organization identity.OrganizationID
	Name         string
	Email        string
	At           time.Time
}

// Validate checks the input.
func (s SignIn) Validate() error {
	if s.Tenant.IsZero() || s.User.IsZero() || s.At.IsZero() {
		return errx.Validation("tenant, user and time are required")
	}
	return nil
}

// BaseHandle derives a handle from the email's local part, else the name. The
// result is a valid handle, though it may be taken.
func (s SignIn) BaseHandle() string {
	local, _, _ := strings.Cut(s.Email, "@")
	for _, raw := range []string{local, s.Name} {
		h := strings.Trim(notHandle.ReplaceAllString(strings.ToLower(raw), "-"), "-")
		if len(h) > MaxHandleLen {
			h = strings.TrimRight(h[:MaxHandleLen], "-")
		}
		if h != "" && !reserved[h] {
			return h
		}
	}
	return "person"
}

// ChangeHandle is the input to change one's own handle.
type ChangeHandle struct{ Handle string }

// Validate checks the input.
func (c ChangeHandle) Validate() error {
	if !handlePattern.MatchString(c.Handle) {
		return errx.Validation("handle must be 1-40 characters: lowercase letters, digits and hyphens, not starting or ending with a hyphen").
			WithDetail("field", "handle")
	}
	if reserved[c.Handle] {
		return errx.Validation("handle "+c.Handle+" is reserved").WithDetail("field", "handle")
	}
	return nil
}
