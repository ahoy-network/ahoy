package botrun

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// MaxDetailBytes is the most a runner may say about what went wrong.
const MaxDetailBytes = 4 << 10

// Run is how a bot has to be, and what the runner last said of it. Each number
// grows with every request, so asking twice while the runner is away is one
// thing to do and none is lost.
type Run struct {
	Tenant  identity.TenantID
	Program identity.ProgramID
	// Runner is the one it runs with, zero while it has none. Left are those it
	// ran with before and that have not said yet that nothing of it is there.
	Runner   identity.BotRunnerID
	Left     []identity.BotRunnerID
	On       bool
	Restarts int64
	Wipes    int64 // of /data, which nothing else deletes
	// Keys are those its environments were given, in their order; zero for one
	// that was not.
	Keys      []identity.WorkspaceKeyID
	Report    Report
	UpdatedAt time.Time // zero for one that never had a runner
	// HandedOverAt is the last change of owner it was renewed for.
	HandedOverAt time.Time
}

// MoveTo returns r with another runner, where it has no files. The new one
// deletes what it may have from when the bot was there before.
func (r Run) MoveTo(to identity.BotRunnerID, at time.Time) Run {
	if !r.UpdatedAt.IsZero() {
		r.Wipes++
		r.Report = Report{Wipes: r.Wipes - 1}
	}
	left := without(r.Left, to)
	if !r.Runner.IsZero() {
		left = append(left, r.Runner)
	}
	r.Runner, r.Left, r.UpdatedAt = to, left, at
	return r
}

// Without returns r once a runner has nothing of it, or is not there any more.
// One that ran with it is off until it has another.
func (r Run) Without(id identity.BotRunnerID) Run {
	if r.Runner == id {
		r.Runner, r.On, r.Report = identity.BotRunnerID{}, false, Report{Wipes: r.Wipes}
	}
	r.Left = without(r.Left, id)
	return r
}

// Nowhere reports whether no runner has anything of it.
func (r Run) Nowhere() bool { return r.Runner.IsZero() && len(r.Left) == 0 }

func without(ids []identity.BotRunnerID, id identity.BotRunnerID) []identity.BotRunnerID {
	return slices.DeleteFunc(slices.Clone(ids), func(x identity.BotRunnerID) bool { return x == id })
}

// State is what the runner says a bot is doing.
type State string

// States. A bot nobody reported has none.
const (
	StateBuilding State = "building"
	StateStarting State = "starting"
	StateRunning  State = "running"
	StateStopped  State = "stopped"
	StateFailed   State = "failed"
)

// Report is what the runner says of a bot.
type Report struct {
	State  State
	Detail string // why it failed
	// Serving is that it is answering, maybe with the version before: another
	// one that cannot be built leaves it as it was.
	Serving bool
	// Up is how many of its environments are answering.
	Up int
	// Revision is of the setup this is about, and Restarts and Wipes how far the
	// runner got.
	Revision int64
	Restarts int64
	Wipes    int64
	// Gone is that nothing is left of a deleted bot.
	Gone bool
	At   time.Time
}

// Validate implements the input contract.
func (r Report) Validate() error {
	switch r.State {
	case StateBuilding, StateStarting, StateRunning, StateStopped, StateFailed:
	default:
		return errx.Validation("unknown state").WithDetail("field", "state")
	}
	if r.Up < 0 || r.Revision < 0 || r.Restarts < 0 || r.Wipes < 0 {
		return errx.Validation("a report has no negative numbers")
	}
	return nil
}

// Tidy returns r with a detail that can be stored: its end, which is where a
// build says what failed.
func (r Report) Tidy() Report {
	text := strings.ToValidUTF8(strings.ReplaceAll(r.Detail, "\x00", ""), "")
	if len(text) > MaxDetailBytes {
		text = text[len(text)-MaxDetailBytes:]
		for len(text) > 0 && !utf8.RuneStart(text[0]) {
			text = text[1:]
		}
	}
	r.Detail = strings.TrimSpace(text)
	return r
}

// Action is something a person asks of a bot.
type Action string

// Actions.
const (
	ActionOn      Action = "on"
	ActionOff     Action = "off"
	ActionRestart Action = "restart"
	ActionWipe    Action = "wipe"
)

// Ask is the input to change how a bot has to be.
type Ask struct{ Action Action }

// Validate implements the input contract.
func (a Ask) Validate() error {
	switch a.Action {
	case ActionOn, ActionOff, ActionRestart, ActionWipe:
		return nil
	}
	return errx.Validation("action must be on, off, restart or wipe").WithDetail("field", "action")
}

// Do returns r once a was asked, and whether that changes anything.
func (r Run) Do(a Action, at time.Time) (Run, bool, error) {
	switch a {
	case ActionOn, ActionOff:
		if r.On == (a == ActionOn) {
			return r, false, nil
		}
		r.On = a == ActionOn
	case ActionRestart:
		if !r.On {
			return r, false, errx.Business("it is off; turn it on instead")
		}
		r.Restarts++
	case ActionWipe:
		r.Wipes++
	}
	r.UpdatedAt = at
	return r, true, nil
}

// Current reports whether what the runner said is about what is wanted now, for
// a bot whose setup has that revision.
func (r Run) Current(revision int64) bool {
	if !r.On && r.Runner.IsZero() {
		return true
	}
	if r.Report.Wipes < r.Wipes {
		return false
	}
	if !r.On {
		return r.Report.State == StateStopped || r.Report.State == ""
	}
	return r.Report.State != StateStopped && r.Report.Revision == revision && r.Report.Restarts == r.Restarts
}

// Desired is what a runner has to make true of a bot.
type Desired struct {
	Program  identity.ProgramID
	Handle   string
	On       bool
	Restarts int64
	Wipes    int64
	Wiped    int64 // the wipes already done
	// Gone is a bot that was deleted or moved, of which nothing has to be left
	// there. What follows is empty for it.
	Gone          bool
	Package       identity.BotPackageID
	Revision      int64
	Env           map[string]string // the settings that go in the environment
	Files         map[string]string // and those that go to a file, by its path in the package
	Environments  int               // how many of it run at once, each with files of its own
	Conversations int               // of each
	// Places are what only one environment gets, in their order: where its pages
	// are.
	Places   []map[string]string
	MemoryMB int
	CPU      float64
}

// Work is everything a runner has to make true, and a name for it that changes
// when any of it does.
type Work struct {
	Mark string
	Bots []Desired
	Logs []identity.ProgramID // the bots whose log someone is looking at
	// Pages is that this server shows the pages of bots, which it reaches through
	// the runner.
	Pages bool
}

// Listed is a program as whoever administers the team sees it.
type Listed struct {
	Run   Run
	Kind  botpack.Kind
	Name  string
	Owner identity.UserID
	// MemoryMB is the most that all of its environments may use.
	MemoryMB int
}

// Status is what the person in charge sees.
type Status struct {
	Run    Run
	Runner RunnerState
	// Current is that the report is about what is wanted now.
	Current bool
	// Missing are the settings the bot cannot start without.
	Missing []string
	// Environments is how many there have to be.
	Environments int
}

// RunnerState is whether there is something to run bots with.
type RunnerState string

// Runner states.
const (
	RunnerNone   RunnerState = "none"
	RunnerOnline RunnerState = "online"
	RunnerSilent RunnerState = "silent"
	// RunnerUnchosen is of a bot without a runner, where there are several.
	RunnerUnchosen RunnerState = "unchosen"
)

// MaxLogBytes is the most that is passed on of a log.
const MaxLogBytes = 128 << 10

// Log is the end of what a bot wrote in its log.
type Log struct{ Text string }

// Validate implements the input contract.
func (l Log) Validate() error {
	if len(l.Text) > MaxLogBytes {
		return errx.Validation("the log is larger than what is passed on")
	}
	return nil
}

// NotFound is the answer for a bot the caller cannot see.
func NotFound() error { return errx.NotFound("bot not found") }
