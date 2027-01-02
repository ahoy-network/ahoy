package cli

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"
)

// What a bot does with what is said in a conversation while it works on it.
const (
	whileSteer = "steer" // it goes in the turn that runs, if the program takes it
	whileQueue = "queue" // it waits for the next one
)

const (
	// steerAgain is how long a bot waits to say something again to a program
	// that had not begun its turn yet.
	steerAgain = time.Second
	// mostWait is the longest that a bot waits for people to finish what they
	// write, since the first thing they said.
	mostWait = 15 * time.Second
)

// turning is what a conversation works on. It is of its keeping lock.
type turning struct {
	batch  []received // what has no answer yet
	done   []received // what it answered before something else was said
	unseen []received // said to the program, and maybe not read by its model
	warned bool       // an answer was given back, which happens once in a turn
	open   bool       // it runs: nothing else gets into one that ended
}

// clear forgets the turn before.
func (t *conversation) clear() {
	t.keeping.Lock()
	defer t.keeping.Unlock()
	t.turning = turning{}
}

// begin starts a turn on some messages.
func (t *conversation) begin(batch []received) {
	t.replied.Store(false)
	t.keeping.Lock()
	defer t.keeping.Unlock()
	t.attend = nil
	t.batch, t.unseen, t.warned, t.open = nil, nil, false, true
	t.add(batch)
}

// reopen goes on with a turn that was halted: what it answered stays answered.
func (t *conversation) reopen() {
	t.keeping.Lock()
	defer t.keeping.Unlock()
	t.warned, t.open = false, true
}

// unsay has it that the program was not told something after all.
func (t *conversation) unsay(what []received) {
	t.keeping.Lock()
	defer t.keeping.Unlock()
	t.unseen = append(what, t.unseen...)
}

// end closes the turn to what comes later.
func (t *conversation) end() {
	t.keeping.Lock()
	defer t.keeping.Unlock()
	t.open = false
}

// add has the turn answer something else. The caller has the lock.
func (t *conversation) add(more []received) {
	t.batch = append(t.batch, more...)
	for _, r := range more {
		if r.message != "" {
			t.attend = append(t.attend, r.message)
		}
	}
}

// enter notes that something got into the turn that runs. What was answered
// before is not asked again if the turn fails.
// The caller has the lock.
func (t *conversation) enter(more []received) {
	if t.replied.Swap(false) {
		t.done, t.batch = append(t.done, t.batch...), nil
	}
	t.add(more)
}

// saw notes that the model has read what was said.
func (t *conversation) saw() {
	t.keeping.Lock()
	defer t.keeping.Unlock()
	t.unseen = nil
}

// unread returns what the program took and its model may not have read, and
// forgets it.
func (t *conversation) unread() []received {
	t.keeping.Lock()
	defer t.keeping.Unlock()
	out := t.unseen
	t.unseen = nil
	return out
}

func (t *conversation) unanswered() []received {
	t.keeping.Lock()
	defer t.keeping.Unlock()
	return slices.Clone(t.batch)
}

func (t *conversation) answeredSome() bool {
	t.keeping.Lock()
	defer t.keeping.Unlock()
	return len(t.done) > 0
}

// attended returns everything that the turn took.
func (t *conversation) attended() []received {
	t.keeping.Lock()
	defer t.keeping.Unlock()
	return slices.Concat(t.done, t.batch)
}

// quiet is what to tell the bot when silence is an answer to all of a batch, or
// the empty string.
func quiet(batch []received) string {
	out := ""
	for _, r := range batch {
		if r.unasked == "" {
			return ""
		}
		out = r.unasked
	}
	return out
}

func textsOf(batch []received) string {
	out := make([]string, len(batch))
	for i, r := range batch {
		out[i] = r.text
	}
	return strings.Join(out, "\n\n")
}

// left reports whether the bot was told to stop, so that nothing else begins.
func (b *bot) left() bool {
	select {
	case <-b.leaving:
		return true
	default:
		return false
	}
}

// pull empties the queue of a conversation.
func (b *bot) pull(t *conversation) []received {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := t.queue
	t.queue = nil
	return out
}

// gather waits for people who write in several messages to finish, where the
// connector says that they do.
func (b *bot) gather(ctx context.Context, t *conversation) {
	for !b.left() {
		b.mu.Lock()
		if len(t.queue) == 0 {
			b.mu.Unlock()
			return
		}
		last := t.queue[len(t.queue)-1]
		until := last.at.Add(last.wait)
		if most := t.queue[0].at.Add(mostWait); most.Before(until) {
			until = most
		}
		b.mu.Unlock()
		rest := time.Until(until)
		if rest <= 0 || b.cli.Wait(ctx, min(rest, steerAgain)) != nil {
			return
		}
	}
}

// join puts in the turn that is about to run what is said meanwhile. What it
// returns is called once the program has ended it, before looking at what was
// answered: it waits for what was on its way.
func (b *bot) join(ctx context.Context, t *conversation, s *sitting, how string, halt <-chan struct{}) func() {
	if b.waits || !s.at.steers || t.to.Draft != "" {
		return func() {}
	}
	b.h.steps.Store(s.session, t.saw)
	running, over := while(ctx, halt) // nothing else begins once its person wants the control
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		for running.Err() == nil {
			again, err := b.steer(ctx, t, s, how)
			switch {
			case err != nil:
				b.cli.warn("ahoy: what was said while the bot works waits for its next turn: %s\n", err)
				return
			case again:
				_ = b.cli.Wait(running, steerAgain)
			default:
				select {
				case <-running.Done():
				case <-t.news:
				}
			}
		}
	}()
	return func() {
		over()
		<-ended
		b.h.steps.Delete(s.session)
	}
}

// steer says what is in the queue in the turn that runs. What does not get in
// goes back to the queue: again reports that it may get in a moment later. So
// does what a program never answered about: twice is better than never.
func (b *bot) steer(ctx context.Context, t *conversation, s *sitting, how string) (again bool, err error) {
	if b.left() {
		return false, nil // the next one answers it
	}
	more := b.pull(t)
	if len(more) == 0 {
		return false, nil
	}
	took, err := s.at.steer(ctx, s.session, "This was said here while you work. Take it into account; if you had already answered, answer this too.\n\n"+
		textsOf(more)+"\n\n"+cmp.Or(quiet(more), how))
	if took {
		t.keeping.Lock()
		t.enter(more)
		t.unseen = append(t.unseen, more...)
		t.keeping.Unlock()
		b.h.diary.asked(t.id, more)
		return false, nil
	}
	b.mu.Lock()
	t.queue = append(more, t.queue...)
	b.mu.Unlock()
	return err == nil, err
}

// catchUp puts in a turn that goes on what was said while it was halted, so that
// the program reads it before it does anything else.
func (b *bot) catchUp(t *conversation) {
	if b.waits || t.to.Draft != "" {
		return
	}
	more := b.pull(t)
	if len(more) == 0 {
		return
	}
	t.keeping.Lock()
	t.enter(more)
	t.unseen = append(t.unseen, more...)
	t.keeping.Unlock()
	b.h.diary.asked(t.id, more)
}

// missed returns, once in each turn, what was said in a conversation that the
// model may not have read when it wrote its answer.
func (b *bot) missed(t *conversation) string {
	if b.waits || b.left() || t.to.Draft != "" {
		return ""
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	t.keeping.Lock()
	defer t.keeping.Unlock()
	if !t.open || t.warned || len(t.unseen)+len(t.queue) == 0 {
		return ""
	}
	more, unread := t.queue, t.unseen
	t.queue, t.unseen, t.warned = nil, nil, true
	if len(more) > 0 {
		t.enter(more)
		b.h.diary.asked(t.id, more)
	}
	return textsOf(slices.Concat(unread, more))
}
