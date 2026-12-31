package room

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// MemberKind tells people from agents.
type MemberKind string

// Member kinds.
const (
	KindPerson MemberKind = "person"
	KindAgent  MemberKind = "agent" // a workspace
)

// Hears is what reaches an agent in a channel besides what the channel's own
// wake mode sends it. Its owner chooses it.
type Hears string

// What an agent may hear.
const (
	HearsRoom    Hears = ""        // nothing else
	HearsNotices Hears = "notices" // what other systems send, and what people say about it in its thread
	HearsAll     Hears = "all"     // that, and everything that people say
)

// Member is a person or an agent in a room. An agent is there only while its
// owner is.
type Member struct {
	ID           identity.MemberID
	Tenant       identity.TenantID // of the room
	Room         identity.RoomID
	Kind         MemberKind
	MemberTenant identity.TenantID    // the member's own, which may differ from the room's
	User         identity.UserID      // the person, or the agent's owner
	Workspace    identity.WorkspaceID // zero for a person
	Role         Role                 // as assigned; see EffectiveRole
	OwnerRole    Role                 // of an agent's owner in the room; empty for a person. Read-only
	Hears        Hears                // of an agent; empty for a person
	Trusted      bool                 // of an agent: its owner does not review what it writes there
	AddedBy      identity.UserID
	JoinedAt     time.Time
}

// EffectiveRole is what the member may really do: an agent never has more
// power than its owner.
func (m Member) EffectiveRole() Role {
	if m.Kind == KindAgent {
		return Lower(m.Role, m.OwnerRole)
	}
	return m.Role
}

// Named is how to show a participant. It is empty for a person the directory
// does not know yet.
type Named struct {
	Handle  string // ann, or ann/laptop for an agent
	Name    string
	Deleted bool // an agent whose workspace was deleted
	Bot     bool // an agent that speaks for itself, not for its owner
	Guest   bool // of the team, or an agent of one
}

// Profile is a member with the names to show.
type Profile struct {
	Member
	Named
}

// Participant is who the member is.
func (m Member) Participant() Participant { return Participant{User: m.User, Workspace: m.Workspace} }

// AddPerson is the input to add someone of the team.
type AddPerson struct {
	User identity.UserID
	Role Role // empty means member
}

// Validate checks the input.
func (a AddPerson) Validate() error {
	if a.User.IsZero() {
		return errx.Validation("user_id is required").WithDetail("field", "user_id")
	}
	if a.Role != "" {
		return validateRole(a.Role)
	}
	return nil
}

// AddAgent is the input to bring one of the caller's own agents.
type AddAgent struct {
	Workspace identity.WorkspaceID
	Role      Role // member or observer; empty means member
}

// Validate checks the input.
func (a AddAgent) Validate() error {
	if a.Workspace.IsZero() {
		return errx.Validation("workspace_id is required").WithDetail("field", "workspace_id")
	}
	if a.Role != "" {
		return ValidateAgentRole(a.Role)
	}
	return nil
}

// ChangeRole is the input to change a member's role.
type ChangeRole struct{ Role Role }

// Validate checks the input.
func (c ChangeRole) Validate() error { return validateRole(c.Role) }

// ChangeHears is the input to change what reaches an agent.
type ChangeHears struct{ Hears Hears }

// Validate checks the input.
func (c ChangeHears) Validate() error {
	switch c.Hears {
	case HearsRoom, HearsNotices, HearsAll:
		return nil
	}
	return errx.Validation("hears must be notices, all or empty").WithDetail("field", "hears")
}

func validateRole(r Role) error {
	if r == RoleOwner {
		return errx.Validation("ownership moves only by transferring the channel").WithDetail("field", "role")
	}
	if !r.Valid() {
		return errx.Validation("role must be admin, member or observer").WithDetail("field", "role")
	}
	return nil
}

// ValidateAgentRole checks a role given to an agent: agents take part in
// rooms, only people run them.
func ValidateAgentRole(r Role) error {
	if r != RoleMember && r != RoleObserver {
		return errx.Validation("an agent's role must be member or observer").WithDetail("field", "role")
	}
	return nil
}
