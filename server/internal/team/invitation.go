package team

import (
	"crypto/sha256"
	"net/mail"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
)

// Limits of an invitation.
const (
	// MaxNameLen is the longest name a new account can have.
	MaxNameLen = 100
	// MaxNoteLen is the longest text for whoever approves.
	MaxNoteLen = 280
	// MaxInvitationRooms is how many rooms one can choose.
	MaxInvitationRooms = 50

	DefaultLinkDays = 7
	MaxLinkDays     = 30
	DefaultLinkUses = 25
	MaxLinkUses     = 100
)

// InvitePolicy says who may bring people into a team.
type InvitePolicy string

// Invite policies. The owner and the administrators always may.
const (
	InviteEveryone InvitePolicy = "everyone"
	// InviteApproval lets the others propose an email, which an administrator
	// decides about.
	InviteApproval InvitePolicy = "approval"
	InviteAdmins   InvitePolicy = "admins"
)

// Door is how people get into a team.
type Door struct {
	Policy InvitePolicy
	// Paused lets nobody new in, whatever invitation they hold.
	Paused bool
}

// Validate checks the door.
func (d Door) Validate() error {
	switch d.Policy {
	case InviteEveryone, InviteApproval, InviteAdmins:
		return nil
	}
	return errx.Validation("policy must be everyone, approval or admins").WithDetail("field", "policy")
}

// InvitationKind says who an invitation is for.
type InvitationKind string

// Invitation kinds.
const (
	InvitationLink  InvitationKind = "link"  // whoever has it, always as a member
	InvitationEmail InvitationKind = "email" // whoever has that address
)

// InvitationState is what became of an invitation.
type InvitationState string

// Invitation states.
const (
	InvitationProposed InvitationState = "proposed" // waits for an administrator
	InvitationOpen     InvitationState = "open"
	InvitationDeclined InvitationState = "declined" // by an administrator, or by whom it was for
	InvitationRevoked  InvitationState = "revoked"
)

// Invitation brings people into a team.
type Invitation struct {
	ID        identity.InvitationID
	Tenant    identity.TenantID
	Kind      InvitationKind
	State     InvitationState
	TokenHash []byte // empty for an email whose token was issued before
	Email     string // in lower case
	// ProviderID is the invitation of the identity provider that an open one by
	// email goes with.
	ProviderID string
	Role       string            // permission.RoleAdmin or permission.RoleMember
	Rooms      []identity.RoomID // besides the ones everybody starts in
	Note       string            // for whoever approves
	MaxUses    int
	Uses       int
	InvitedBy  identity.UserID
	DecidedBy  identity.UserID // who approved or declined a proposal
	CreatedAt  time.Time
	ExpiresAt  time.Time // zero for a proposal
}

// Usable reports whether the invitation lets someone in at some time.
func (i Invitation) Usable(at time.Time) bool {
	return i.State == InvitationOpen && i.Uses < i.MaxUses && at.Before(i.ExpiresAt)
}

// HashInvitationToken is the stored form of a token.
func HashInvitationToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// IssuedInvitation is an invitation just made or approved. The token is not
// shown again.
type IssuedInvitation struct {
	Invitation
	Token    string   // empty for a proposal
	Delivery Delivery // of an email
}

// InviteByEmail is the input to invite the person with an address.
type InviteByEmail struct {
	Email string
	Role  string // empty means member; only administrators choose another
	Rooms []identity.RoomID
	Note  string
}

// Address is an email in the form it is stored and compared.
func Address(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

func validAddress(email string) error {
	email = Address(email)
	if a, err := mail.ParseAddress(email); err != nil || a.Address != email || len(email) > 254 {
		return errx.Validation("a valid email is required").WithDetail("field", "email")
	}
	return nil
}

func validRooms(rooms []identity.RoomID) error {
	if len(rooms) > MaxInvitationRooms {
		return errx.Validation("an invitation has at most 50 channels").WithDetail("field", "rooms")
	}
	return nil
}

// Validate checks the input.
func (i InviteByEmail) Validate() error {
	if err := validAddress(i.Email); err != nil {
		return err
	}
	if i.Role != "" && i.Role != permission.RoleAdmin && i.Role != permission.RoleMember {
		return errx.Validation("role must be admin or member").WithDetail("field", "role")
	}
	if len([]rune(strings.TrimSpace(i.Note))) > MaxNoteLen {
		return errx.Validation("note is at most 280 characters").WithDetail("field", "note")
	}
	return validRooms(i.Rooms)
}

// InviteByLink is the input to make a link.
type InviteByLink struct {
	Days    int // zero means DefaultLinkDays
	MaxUses int // zero means DefaultLinkUses
	Rooms   []identity.RoomID
}

// Validate checks the input.
func (i InviteByLink) Validate() error {
	if i.Days < 0 || i.Days > MaxLinkDays {
		return errx.Validation("a link lasts from 1 to 30 days").WithDetail("field", "days")
	}
	if i.MaxUses < 0 || i.MaxUses > MaxLinkUses {
		return errx.Validation("a link has from 1 to 100 uses").WithDetail("field", "max_uses")
	}
	return validRooms(i.Rooms)
}

// LinkSignup is the input of someone without an account who has a link.
type LinkSignup struct {
	Token string
	Email string
}

// Validate checks the input.
func (l LinkSignup) Validate() error {
	if l.Token == "" {
		return errx.Validation("token is required").WithDetail("field", "token")
	}
	return validAddress(l.Email)
}

// LinkPreview is what whoever holds a link may know before joining.
type LinkPreview struct {
	Team      Team
	Inviter   string // their name, which may be empty
	ExpiresAt time.Time
	// SignUp is that someone without an account can make one with the link.
	SignUp bool
}

// Received is an invitation as the person it is for sees it.
type Received struct {
	ID        identity.InvitationID
	Team      Team
	Inviter   string // their name, which may be empty
	ExpiresAt time.Time
}

// Delivery says what became of the email of an invitation.
type Delivery string

// Deliveries.
const (
	DeliverySent    Delivery = "sent"
	DeliveryFailed  Delivery = "failed"
	DeliverySkipped Delivery = "skipped" // the identity provider sends no email
	// DeliveryPending is an invitation the person had before: it still works,
	// and its token is not known again.
	DeliveryPending Delivery = "pending"
)

// Invited is an invitation to the team.
type Invited struct {
	ID        string // in the identity provider
	Token     string // opens it; empty for DeliveryPending
	ExpiresAt time.Time
	Delivery  Delivery
	Role      string // one of permission.Roles; empty when it is none of them
}

// Preview is what whoever holds the token may know before accepting.
type Preview struct {
	Organization     identity.OrganizationID
	Tenant           identity.TenantID
	Team             string
	Slug             string
	Inviter          string // their name, which may be empty
	Email            string // masked
	ExpiresAt        time.Time
	PasswordRequired bool // it creates an account that signs in with a password
}

// Acceptance is the input to accept an invitation.
type Acceptance struct {
	Token    string
	Name     string
	Password string // only when the preview requires it
}

// Validate checks the input. The identity provider checks the password.
func (a Acceptance) Validate() error {
	if a.Token == "" {
		return errx.Validation("token is required").WithDetail("field", "token")
	}
	if len([]rune(strings.TrimSpace(a.Name))) > MaxNameLen {
		return errx.Validation("name is at most 100 characters").WithDetail("field", "name")
	}
	return nil
}

// ErrInvalidInvitation is the one answer for a token that is unknown, expired,
// used or revoked.
func ErrInvalidInvitation() error {
	return errx.NotFound("this invitation is not valid: it may have expired, been used or been revoked")
}

// ErrPaused is the answer to whoever invites, or is invited, while nobody new
// gets in.
func ErrPaused() error {
	return errx.Business("invitations to this server are paused: nobody new can join for the moment")
}
