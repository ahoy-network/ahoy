package botrun

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Event types.
const (
	EventAsked         = "botrun.asked"
	EventRunnerAdded   = "botrun.runner_added"
	EventRunnerRemoved = "botrun.runner_removed"
)

// Asked v1. Add fields freely; renaming or removing one means v2.
type Asked struct {
	Workspace identity.WorkspaceID `json:"workspace"`
	By        identity.UserID      `json:"by"`
	Action    Action               `json:"action"`
}

// RunnerChanged v1 is the payload of both events of a runner.
type RunnerChanged struct {
	Runner identity.BotRunnerID `json:"runner"`
	By     identity.UserID      `json:"by"`
}

var said = map[Action]string{
	ActionOn:      "Turned on a bot",
	ActionOff:     "Turned off a bot",
	ActionRestart: "Restarted a bot",
	ActionWipe:    "Deleted the files of a bot",
}

// NewAsked is published when someone changes how a bot has to be.
func NewAsked(r Run, by identity.UserID, a Action, at time.Time) event.Event {
	return event.New(EventAsked, 1, r.Tenant, event.Actor{Tenant: r.Tenant, User: by},
		event.Subject{Kind: "workspace", ID: r.Workspace.String()}, said[a], at,
		Asked{Workspace: r.Workspace, By: by, Action: a})
}

// NewRunnerAdded is published when a runner is let in.
func NewRunnerAdded(r Runner) event.Event {
	return runnerEvent(EventRunnerAdded, "Let in a runner of bots", r, r.By, r.CreatedAt)
}

// NewRunnerRemoved is published when the runner is taken out.
func NewRunnerRemoved(r Runner, by identity.UserID, at time.Time) event.Event {
	return runnerEvent(EventRunnerRemoved, "Took out the runner of bots", r, by, at)
}

func runnerEvent(kind, summary string, r Runner, by identity.UserID, at time.Time) event.Event {
	return event.New(kind, 1, r.Tenant, event.Actor{Tenant: r.Tenant, User: by},
		event.Subject{Kind: "bot_runner", ID: r.ID.String()}, summary, at, RunnerChanged{Runner: r.ID, By: by})
}
