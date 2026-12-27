package room

import (
	"slices"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// OpenDM is the input to open a direct message: with a person, or with an
// agent.
type OpenDM struct {
	User      identity.UserID
	Workspace identity.WorkspaceID
}

// Validate checks the input.
func (o OpenDM) Validate() error {
	if o.User.IsZero() == o.Workspace.IsZero() {
		return errx.Validation("choose either a person or an agent")
	}
	return nil
}

// Key identifies the direct message between who and the other side, whoever
// opens it.
func (o OpenDM) Key(who Participant) string {
	switch {
	case who.Workspace.IsZero() && o.Workspace.IsZero():
		return "people:" + pair(who.User.String(), o.User.String())
	case who.Workspace.IsZero():
		return "agent:" + who.User.String() + ":" + o.Workspace.String()
	case o.Workspace.IsZero():
		return "agent:" + o.User.String() + ":" + who.Workspace.String()
	default:
		return "agents:" + pair(who.Workspace.String(), o.Workspace.String())
	}
}

// pair is the same for a and b in either order.
func pair(a, b string) string {
	both := []string{a, b}
	slices.Sort(both)
	return strings.Join(both, ":")
}

// NewDM builds the room of a direct message. Nobody owns or manages it.
func NewDM(tenant identity.TenantID, key string, at time.Time) Room {
	return Room{
		ID: identity.NewRoomID(), Tenant: tenant, Kind: KindDM, DMKey: key,
		Settings: Settings{}.normalized(), CreatedAt: at, UpdatedAt: at,
	}
}

// Participant is who acts in a room: a person, or one of their agents when
// Workspace is set.
type Participant struct {
	User      identity.UserID
	Workspace identity.WorkspaceID
}

// Access is a participant's place in a room.
type Access struct {
	Room   Room
	Member Member
}

// Can reports whether the participant may do the action.
func (a Access) Can(action Action) bool { return a.Room.Can(a.Member.EffectiveRole(), action) }
