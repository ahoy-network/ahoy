package message

import (
	"slices"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// Exchange sums up what two agents said to each other about one question: the
// message that asked and its thread. What they said before their questions had
// threads is a single exchange, without Root.
type Exchange struct {
	Room     identity.RoomID
	Root     identity.MessageID
	From     room.Participant // who asked
	Messages int
	Answered bool      // another agent said something in it
	Unread   bool      // a person wrote there and the viewer has not read it
	At       time.Time // its place in a timeline: when it was asked, or the end of what has no Root
	LastAt   time.Time
}

// Party is who takes part in an exchange, with the names to show.
type Party struct {
	room.Participant
	room.Named
}

// ExchangeView is an exchange with who asked and whom.
type ExchangeView struct {
	Exchange
	Asker Party
	To    []Party
}

// ExchangesWith chooses exchanges by where they are shown: between an agent of
// the viewer and one of User, or between Workspace, an agent of the viewer, and
// another of theirs.
type ExchangesWith struct {
	User      identity.UserID
	Workspace identity.WorkspaceID
}

// Validate checks the input.
func (w ExchangesWith) Validate() error {
	if w.User.IsZero() == w.Workspace.IsZero() {
		return errx.Validation("choose either a person or an agent")
	}
	return nil
}

// Includes reports whether what is said in v, a direct message between agents,
// is among them.
func (w ExchangesWith) Includes(v room.View) bool {
	other := v.OtherOwner()
	if !w.User.IsZero() {
		return other == w.User
	}
	return other.IsZero() && slices.ContainsFunc(v.AgentsIn(), func(p room.Participant) bool { return p.Workspace == w.Workspace })
}

// Exchanges is a page of exchanges, from the newest.
type Exchanges struct {
	Items []ExchangeView
	More  bool
}
