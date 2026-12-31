package push

import (
	"context"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Commands change where and of what a person is told, and tell them. Someone
// else's device is NotFound.
type Commands interface {
	// Register turns notices on for a browser. It serves one person: it stops
	// being anyone else's.
	Register(ctx context.Context, tenant identity.TenantID, user identity.UserID, session identity.SessionID, input Register) (Device, error)
	// Renew notes that Ahoy was opened on a device, which may have another
	// address by now. One that was removed is NotFound: only Register, which the
	// person asks for, brings it back.
	Renew(ctx context.Context, tenant identity.TenantID, user identity.UserID, session identity.SessionID, id identity.PushDeviceID, input Register) (Device, error)
	Remove(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.PushDeviceID) error
	// Test sends a notice at once.
	Test(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.PushDeviceID) error
	SetPreferences(ctx context.Context, tenant identity.TenantID, user identity.UserID, p Preferences) error
	// EndSession turns off the devices of a session that was signed out.
	EndSession(ctx context.Context, user identity.UserID, session identity.SessionID) error

	// Said leaves a notice for whoever a message is for.
	Said(ctx context.Context, tenant identity.TenantID, id identity.MessageID) error
	// Proposed leaves one for whoever manages the room of a proposal.
	Proposed(ctx context.Context, tenant identity.TenantID, room identity.RoomID, id identity.ContextProposalID, at time.Time) error
	// Left leaves one for the person something waits for.
	Left(ctx context.Context, tenant identity.TenantID, input Waits) error

	// SendDue sends, in every team, what has waited enough and still matters,
	// and returns how many it sent. Several replicas may run it at once. What
	// fails is tried again later and is part of the error.
	SendDue(ctx context.Context) (int, error)
	// Forget deletes, in every team, the devices where Ahoy was not opened for
	// Forgotten.
	Forget(ctx context.Context) error
}

// Queries read a person's own.
type Queries interface {
	Overview(ctx context.Context, tenant identity.TenantID, user identity.UserID) (Overview, error)
}

// Sender hands a notice to the push service of a device.
type Sender interface {
	// Send returns ErrGone when the device no longer wants notices. No error
	// tells the address.
	Send(ctx context.Context, to Address, text Text) error
	PublicKey() string
}

// Pending counts what a person has not read or decided, in every team of theirs.
type Pending interface {
	Pending(ctx context.Context, user identity.UserID) (int, error)
}

// Finder looks in every team.
type Finder interface {
	// Devices returns those of a person opened after since, the last one first.
	// One whose address can no longer be read, because the secret of the server
	// changed, has none until it is renewed. So do those of Take.
	Devices(ctx context.Context, user identity.UserID, since time.Time) ([]Device, error)
	// Take returns notices that are due, the oldest first, counts an attempt and
	// makes them due again at until: whoever takes one has that long to finish.
	Take(ctx context.Context, now, until time.Time, limit int) ([]Taken, error)
	// DeleteIdle deletes the devices last opened before a time.
	DeleteIdle(ctx context.Context, before time.Time) error
}

// Repository persists devices, preferences and the notices on their way.
type Repository interface {
	// AddDevice adds a device. Any other with the same address goes, with its
	// notices.
	AddDevice(ctx context.Context, d Device) error
	// RenewDevice is like AddDevice for one that is there, and reports false
	// when it is not.
	RenewDevice(ctx context.Context, d Device) (bool, error)
	// DeleteDevice takes its notices along, and reports false when it was not
	// there.
	DeleteDevice(ctx context.Context, d Device) (bool, error)

	// Preferences returns Everything for someone who chose nothing.
	Preferences(ctx context.Context, tenant identity.TenantID, user identity.UserID) (Preferences, error)
	SetPreferences(ctx context.Context, tenant identity.TenantID, user identity.UserID, p Preferences) error

	// AddNotice changes nothing when the device already has one of the subject.
	AddNotice(ctx context.Context, n Notice) error
	// Postpone stores when it is due.
	Postpone(ctx context.Context, n Notice) error
	DeleteNotice(ctx context.Context, n Notice) error
}
