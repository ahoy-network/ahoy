// Package agentsession is the AgentSessions domain: which open session of an
// agent speaks as each workspace. A workspace has one at most and a session is
// in one at most, so attaching another takes the place of the first.
package agentsession

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

const (
	// chatLease is how long the session of one chat counts as alive after its
	// last sign of life. The ahoy program and the plugins of Ahoy give one every
	// 30 seconds.
	chatLease = 90 * time.Second
	// quietLease is the same for a session opened with a workspace key or shared
	// by the chats of a connected app, which say nothing while they are idle.
	quietLease = 30 * time.Minute
)

// Credential is what a session was opened with: a machine, a workspace key or a
// connected app.
type Credential struct {
	Machine identity.MachineID
	Key     identity.WorkspaceKeyID
	App     identity.ConnectedAppID
}

// one reports whether it is exactly one of them.
func (c Credential) one() bool {
	n := 0
	for _, zero := range []bool{c.Machine.IsZero(), c.Key.IsZero(), c.App.IsZero()} {
		if !zero {
			n++
		}
	}
	return n == 1
}

// Ref names a session. The id alone names nothing: it goes with the credential
// that opened it.
type Ref struct {
	ID         identity.AgentSessionID
	Credential Credential
}

// Validate checks that the session has an id and exactly one credential.
func (r Ref) Validate() error {
	if r.ID.IsZero() {
		return errx.Validation("the session has no id")
	}
	if !r.Credential.one() {
		return errx.Validation("a session is opened with either a machine, a key or an app")
	}
	return nil
}

// shared reports whether it is the one session of all the chats of an app, which
// has the app's own id.
func (r Ref) shared() bool {
	return !r.Credential.App.IsZero() && r.ID.String() == r.Credential.App.String()
}

// Lease is how long the session counts as alive after a sign of life.
func (r Ref) Lease() time.Duration {
	if r.shared() || !r.Credential.Key.IsZero() {
		return quietLease
	}
	return chatLease
}

// State is what the agent of a session is doing, as its program tells it.
type State string

// States. The empty one is that of a program that does not tell.
const (
	StateUnknown State = ""
	StateWorking State = "working" // in the middle of a turn
	StateWaiting State = "waiting" // for its owner to allow or answer something
	StateIdle    State = "idle"    // its turn ended
)

// Validate checks that it is a state a program can tell.
func (s State) Validate() error {
	switch s {
	case StateWorking, StateWaiting, StateIdle:
		return nil
	}
	return errx.Validation("the state is working, waiting or idle")
}

// Session is an open session attached to a workspace.
type Session struct {
	Ref
	Tenant     identity.TenantID
	Workspace  identity.WorkspaceID
	Owner      identity.UserID
	Tool       string // what the client calls itself; nobody verifies it
	State      State  // the last it told; it holds while the session is online
	AttachedAt time.Time
	ExpiresAt  time.Time
}

// Online reports whether the session is known to be alive. One that is not
// stays attached: it is back as soon as it says something.
func (s Session) Online(now time.Time) bool { return now.Before(s.ExpiresAt) }

// Via names what a session was opened with: "machine", "key" or "app".
func (r Ref) Via() string {
	switch {
	case !r.Credential.App.IsZero():
		return "app"
	case !r.Credential.Key.IsZero():
		return "key"
	}
	return "machine"
}

// LastSeen is when the session last gave a sign of life: its expiry less the
// lease it was given.
func (s Session) LastSeen() time.Time { return s.ExpiresAt.Add(-s.Lease()) }

// Presence is a session as seen by whoever asks about the workspace.
type Presence struct {
	Session
	Online bool
}

// Attach is the input to put a session in a workspace.
type Attach struct {
	Ref       Ref
	Workspace identity.WorkspaceID
	Tool      string
}

// Validate checks the input.
func (a Attach) Validate() error {
	if a.Workspace.IsZero() {
		return errx.Validation("say which workspace")
	}
	return a.Ref.Validate()
}

// Attachment is the result of attaching.
type Attachment struct {
	Session Session
	// Replaced says another session was in the workspace and no longer is.
	Replaced bool
}

// Reason is why a session left its workspace.
type Reason string

// Reasons.
const (
	ReasonAsked      Reason = "asked"       // it was told to leave
	ReasonClosed     Reason = "closed"      // it ended
	ReasonReplaced   Reason = "replaced"    // another one took the workspace
	ReasonMoved      Reason = "moved"       // it went to another workspace
	ReasonRevoked    Reason = "revoked"     // its credential no longer works
	ReasonDeleted    Reason = "deleted"     // its workspace was deleted
	ReasonHandedOver Reason = "handed_over" // its workspace went to another person
)
