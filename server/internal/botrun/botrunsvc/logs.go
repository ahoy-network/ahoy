package botrunsvc

import (
	"context"
	"sync"

	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// logs joins who looks at the log of a bot with the runner that has it. Nothing
// is kept: with several replicas, both have to reach the same one.
type logs struct {
	mu      sync.Mutex
	runners map[identity.BotRunnerID]*asking
}

type asking struct {
	wake  chan struct{}
	bots  map[identity.WorkspaceID][]chan string
	fresh map[identity.WorkspaceID]bool // not told to the runner yet
}

func newLogs() *logs { return &logs{runners: map[identity.BotRunnerID]*asking{}} }

// of is called with the lock held.
func (l *logs) of(id identity.BotRunnerID) *asking {
	a := l.runners[id]
	if a == nil {
		a = &asking{wake: make(chan struct{}, 1), bots: map[identity.WorkspaceID][]chan string{}, fresh: map[identity.WorkspaceID]bool{}}
		l.runners[id] = a
	}
	return a
}

func (l *logs) ready(id identity.BotRunnerID) <-chan struct{} {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.of(id).wake
}

// ask waits for the log of a bot, and says false when it does not come.
func (l *logs) ask(ctx context.Context, runner identity.BotRunnerID, bot identity.WorkspaceID) (string, bool) {
	mine := make(chan string, 1)
	l.mu.Lock()
	a := l.of(runner)
	a.bots[bot], a.fresh[bot] = append(a.bots[bot], mine), true
	l.mu.Unlock()
	select {
	case a.wake <- struct{}{}:
	default:
	}
	select {
	case text := <-mine:
		return text, true
	case <-ctx.Done():
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	left := a.bots[bot][:0]
	for _, other := range a.bots[bot] {
		if other != mine {
			left = append(left, other)
		}
	}
	if a.bots[bot] = left; len(left) == 0 {
		delete(a.bots, bot)
		delete(a.fresh, bot)
	}
	return "", false
}

// asked returns the bots whose log is wanted, each once.
func (l *logs) asked(runner identity.BotRunnerID) []identity.WorkspaceID {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := []identity.WorkspaceID{}
	a := l.of(runner)
	for id := range a.fresh {
		out = append(out, id)
	}
	clear(a.fresh)
	return out
}

func (l *logs) give(runner identity.BotRunnerID, bot identity.WorkspaceID, text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	a := l.of(runner)
	for _, waiting := range a.bots[bot] {
		waiting <- text
	}
	delete(a.bots, bot)
}
