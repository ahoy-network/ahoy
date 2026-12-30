package botrun

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Event types.
const (
	EventAsked            = "botrun.asked"
	EventMoved            = "botrun.moved"
	EventRunnerAdded      = "botrun.runner_added"
	EventRunnerRenamed    = "botrun.runner_renamed"
	EventRunnerKeyChanged = "botrun.runner_key_changed"
	EventRunnerRemoved    = "botrun.runner_removed"
)

// Asked v1. Add fields freely; renaming or removing one means v2.
type Asked struct {
	Workspace identity.WorkspaceID `json:"workspace"`
	By        identity.UserID      `json:"by"`
	Action    Action               `json:"action"`
}

// Moved v1. Add fields freely; renaming or removing one means v2.
type Moved struct {
	Workspace identity.WorkspaceID `json:"workspace"`
	By        identity.UserID      `json:"by"`
	To        identity.BotRunnerID `json:"to"`
}

// RunnerChanged v1 is the payload of every event of a runner.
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

// NewMoved is published when a bot is to run with another runner.
func NewMoved(r Run, by identity.UserID, at time.Time) event.Event {
	return event.New(EventMoved, 1, r.Tenant, event.Actor{Tenant: r.Tenant, User: by},
		event.Subject{Kind: "workspace", ID: r.Workspace.String()}, "Chose the machine of a bot", at,
		Moved{Workspace: r.Workspace, By: by, To: r.Runner})
}

// NewRunnerAdded is published when a runner is let in.
func NewRunnerAdded(r Runner) event.Event {
	return runnerEvent(EventRunnerAdded, "Let in a runner of bots", r, r.By, r.CreatedAt)
}

// NewRunnerRenamed is published when a runner is called something else.
func NewRunnerRenamed(r Runner, by identity.UserID, at time.Time) event.Event {
	return runnerEvent(EventRunnerRenamed, "Renamed a runner of bots", r, by, at)
}

// NewRunnerKeyChanged is published when a runner gets another secret.
func NewRunnerKeyChanged(r Runner, by identity.UserID, at time.Time) event.Event {
	return runnerEvent(EventRunnerKeyChanged, "Changed the key of a runner of bots", r, by, at)
}

// NewRunnerRemoved is published when a runner is taken out.
func NewRunnerRemoved(r Runner, by identity.UserID, at time.Time) event.Event {
	return runnerEvent(EventRunnerRemoved, "Took out a runner of bots", r, by, at)
}

func runnerEvent(kind, summary string, r Runner, by identity.UserID, at time.Time) event.Event {
	return event.New(kind, 1, r.Tenant, event.Actor{Tenant: r.Tenant, User: by},
		event.Subject{Kind: "bot_runner", ID: r.ID.String()}, summary, at, RunnerChanged{Runner: r.ID, By: by})
}
