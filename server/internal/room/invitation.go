package room

import (
	"crypto/sha256"
	"net/mail"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/team"
)

// InvitationKind says who an invitation is for.
type InvitationKind string

// Invitation kinds.
const (
	InvitationLink  InvitationKind = "link"  // anyone of the team who has it
	InvitationEmail InvitationKind = "email" // one person who is not in the team yet
)

// Limits of a link.
const (
	DefaultLinkDays = 7
	MaxLinkDays     = 30
	MaxLinkUses     = 1000
)

// Invitation lets people into a room with a role. It outlives the membership
// of whoever made it, and goes away with the room.
type Invitation struct {
	ID        identity.InvitationID
	Tenant    identity.TenantID
	Room      identity.RoomID
	Kind      InvitationKind
	Role      Role
	TokenHash []byte // empty when the token was issued before and is not known
	Email     string // of InvitationEmail, in lower case
	// TeamInvitation is the one of the identity provider that InvitationEmail
	// goes with. Several rooms may share it.
	TeamInvitation string
	Issued         bool // Ahoy created TeamInvitation, so it may withdraw it
	MaxUses        int  // zero is unlimited
	Uses           int
	InvitedBy      identity.UserID
	CreatedAt      time.Time
	ExpiresAt      time.Time
	RevokedAt      *time.Time
	Guest          bool // of InvitationEmail: they come to the team as a guest
}

// Spent reports whether nobody else can use the invitation, expired or not.
func (i Invitation) Spent() bool {
	return i.RevokedAt != nil || (i.MaxUses > 0 && i.Uses >= i.MaxUses)
}

// Open reports whether the invitation can still be used at some time.
func (i Invitation) Open(at time.Time) bool { return !i.Spent() && at.Before(i.ExpiresAt) }

// Redeemable is Open for whoever holds the token. The identity provider
// already decided whether an email invitation was accepted in time.
func (i Invitation) Redeemable(at time.Time) bool {
	return !i.Spent() && (i.Kind == InvitationEmail || at.Before(i.ExpiresAt))
}

// HashInvitationToken is the stored form of a token.
func HashInvitationToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// InvitationView is an invitation with the name of who made it.
type InvitationView struct {
	Invitation
	Inviter Named
}

// IssuedInvitation is an invitation just made. The token is not shown again.
type IssuedInvitation struct {
	InvitationView
	Token    string        // empty for team.DeliveryPending
	Delivery team.Delivery // of InvitationEmail
}

// InviteByLink is the input to make a link.
type InviteByLink struct {
	Role    Role // empty means member
	Days    int  // zero means DefaultLinkDays
	MaxUses int  // zero is unlimited
}

// Validate checks the input.
func (i InviteByLink) Validate() error {
	if i.Role != "" {
		if err := validateRole(i.Role); err != nil {
			return err
		}
	}
	if i.Days < 0 || i.Days > MaxLinkDays {
		return errx.Validation("a link lasts from 1 to 30 days").WithDetail("field", "days")
	}
	if i.MaxUses < 0 || i.MaxUses > MaxLinkUses {
		return errx.Validation("a link has at most 1000 uses").WithDetail("field", "max_uses")
	}
	return nil
}

// InviteByEmail is the input to invite someone who is not in the team.
type InviteByEmail struct {
	Email string
	Role  Role // in the room; empty means member
	Guest bool // in the team they are a guest, instead of a member
}

// Address is the email in the form it is stored and compared.
func (i InviteByEmail) Address() string { return strings.ToLower(strings.TrimSpace(i.Email)) }

// Validate checks the input.
func (i InviteByEmail) Validate() error {
	if a, err := mail.ParseAddress(i.Address()); err != nil || a.Address != i.Address() || len(a.Address) > 254 {
		return errx.Validation("a valid email is required").WithDetail("field", "email")
	}
	if i.Guest && i.Role.Can(ActionManage) {
		return errx.Validation("a guest of the server cannot manage a channel").WithDetail("field", "role")
	}
	if i.Role != "" {
		return validateRole(i.Role)
	}
	return nil
}

// Ownerless is a room whose owner left the team or became a guest, as an
// administrator of the team sees it: who is in it, and nothing said in it.
type Ownerless struct {
	Room
	Owner  Profile
	People []Profile // who can own it: still in the team, and not a guest
}
