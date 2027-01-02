package botturn

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Event types.
const (
	EventMoved    = "botturn.moved"
	EventAsked    = "botturn.asked"
	EventAnswered = "botturn.answered"
)

// Moved v1 says that who has the turn changed. Add fields freely; renaming or
// removing one means v2.
type Moved struct {
	Workspace identity.WorkspaceID `json:"workspace"`
	Owner     identity.UserID      `json:"owner"`
	Place     int                  `json:"place"`
	State     State                `json:"state"`
	Ended     End                  `json:"ended"`
}

// AskMoved v1 is the payload of asked and answered. What the bot needs is not in
// it.
type AskMoved struct {
	Ask       identity.BotAskID    `json:"ask"`
	Workspace identity.WorkspaceID `json:"workspace"`
	Owner     identity.UserID      `json:"owner"`
	Room      identity.RoomID      `json:"room"`
}

var moves = map[State]string{
	StateBot:      "Gave the control back to a bot",
	StateStopping: "Asked for the control of a bot",
	StateTaken:    "Took the control of a bot",
}

// NewMoved is published when the turn changes, or lasts longer.
func NewMoved(t Turn, at time.Time) event.Event {
	summary := moves[t.State]
	switch t.Ended {
	case EndTime:
		summary = "The time with the control of a bot ended"
	case EndRestarted:
		summary = "A bot started again, and has the control"
	case EndUnstopped:
		summary = "A bot did not stop to give the control"
	}
	return event.New(EventMoved, 1, t.Tenant, event.Actor{Tenant: t.Tenant, User: t.Owner},
		event.Subject{Kind: "workspace", ID: t.Bot.String()}, summary, at,
		Moved{Workspace: t.Bot, Owner: t.Owner, Place: t.Place, State: t.State, Ended: t.Ended})
}

// NewAsked is published when a bot needs the person.
func NewAsked(a Ask) event.Event {
	return asked(EventAsked, "A bot asked its person to do something", event.Actor{User: a.Owner, Workspace: a.Bot}, a, a.CreatedAt)
}

// NewAnswered is published when the person said, or it waits for nobody.
func NewAnswered(a Ask, at time.Time) event.Event {
	return asked(EventAnswered, "Answered what a bot asked to be done", event.Actor{User: a.Owner}, a, at)
}

func asked(typ, summary string, actor event.Actor, a Ask, at time.Time) event.Event {
	actor.Tenant = a.Tenant
	return event.New(typ, 1, a.Tenant, actor, event.Subject{Kind: "workspace", ID: a.Bot.String()}, summary, at,
		AskMoved{Ask: a.ID, Workspace: a.Bot, Owner: a.Owner, Room: a.Room})
}
