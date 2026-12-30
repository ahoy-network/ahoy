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

// BetweenAgents reports whether r is the direct message of two agents. Their
// owners are in it, but it is not addressed to them.
func (r Room) BetweenAgents() bool { return r.Between() == BetweenAgents }

// Between says who a direct message is between, whoever else reads it.
type Between string

// Betweens.
const (
	BetweenPeople Between = "people"
	BetweenMixed  Between = "mixed" // a person and an agent
	BetweenAgents Between = "agents"
)

// Between is empty for a room.
func (r Room) Between() Between {
	kind, _, _ := strings.Cut(r.DMKey, ":")
	return map[string]Between{"people": BetweenPeople, "agent": BetweenMixed, "agents": BetweenAgents}[kind]
}

// WithOwner reports whether r is the direct message of agent and its owner.
func (r Room) WithOwner(agent Participant) bool {
	return !agent.Workspace.IsZero() && r.DMKey == OpenDM{User: agent.User}.Key(agent)
}

// Released is the key of a direct message whose agent left, so that writing to
// the agent starts another one. It says who it was between, as DMKey does, and
// no other key looks like it.
func (r Room) Released() string {
	kind, _, _ := strings.Cut(r.DMKey, ":")
	return kind + ":released:" + r.ID.String()
}

// OtherOwner is the person who reads a direct message between agents besides
// the viewer; zero when both agents are the viewer's.
func (v View) OtherOwner() identity.UserID {
	for _, p := range v.With {
		if p.Kind == KindPerson {
			return p.User
		}
	}
	return identity.UserID{}
}

// AgentsIn returns the agents of a direct message.
func (v View) AgentsIn() []Participant {
	var out []Participant
	for _, p := range v.With {
		if p.Kind == KindAgent {
			out = append(out, p.Participant())
		}
	}
	return out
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
