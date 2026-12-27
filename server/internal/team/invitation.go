package team

import (
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
)

// MaxNameLen is the longest name a new account can have.
const MaxNameLen = 100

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
}

// Preview is what whoever holds the token may know before accepting.
type Preview struct {
	Team             string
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
