package cli

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Who has what only one can use, as the server says.
const (
	turnOfBot    = "bot"
	turnStopping = "stopping" // the person asked for it
	turnTaken    = "taken"
)

// How the last turn of the person ended.
const (
	endedGiven = "given"
	endedTime  = "time"
)

const (
	// stopLimit is how long the program of a bot may take to stop once it is told
	// to. Then it is ended, so that the person never has the screen with something
	// else moving it. The server waits for a little longer.
	stopLimit = 15 * time.Second
	// cancelAgain is how often a program that goes on is told again to stop: it may
	// not have begun when it was told.
	cancelAgain = time.Second

	askTool   = "ask_person_to_act"
	handsItem = "hands:"
)

var (
	errHalted = errors.New("the person in charge took the control")
	// errLeft is that the bot was told to stop while it waited for its person.
	errLeft = errors.New("the bot was told to stop")
)

var askDefinition = json.RawMessage(`{"name":"ask_person_to_act","title":"Ask the person in charge to do something","description":"Ask the person in charge of you to do something with their own hands in what you share with them, such as your browser, your desktop or your terminal. They see it beside the conversation. Use it for what only they can or should do: sign in, write a code they got, solve a captcha, pay. You are told here once they did it.","inputSchema":{"type":"object","properties":{"what":{"type":"string","description":"what they have to do, in one or two sentences, up to 500 characters; say where it is"}},"required":["what"],"additionalProperties":false},"annotations":{"readOnlyHint":false,"destructiveHint":false,"openWorldHint":true}}`)

// baton says whether the bot may work, or its person has what only one can use.
type baton struct {
	loaded chan struct{} // closed once it is known, or that it cannot be

	mu      sync.Mutex
	asks    bool          // it may ask its person to do something
	held    bool          // the person has it, or asked for it
	free    chan struct{} // closed when the bot has it again
	halt    chan struct{} // closed when what runs has to stop
	working int
	still   chan struct{} // closed when nothing runs, while it is held
	times   int           // how often the person had it
	word    string        // what the bot is told of the last time
}

func newBaton() *baton {
	return &baton{loaded: make(chan struct{}), halt: make(chan struct{})}
}

func closed(c <-chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}

// enter begins to work, or returns what to wait for. Halt is closed when it has to
// stop.
func (b *baton) enter() (halt, wait <-chan struct{}) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.held {
		return nil, b.free
	}
	b.working++
	return b.halt, nil
}

func (b *baton) leave() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.working--; b.working == 0 && b.held {
		close(b.still)
	}
}

// hold stops what runs and lets nothing begin. What it returns is closed once
// nothing runs.
func (b *baton) hold() <-chan struct{} {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.held {
		b.held, b.free, b.still = true, make(chan struct{}), make(chan struct{})
		close(b.halt)
		if b.working == 0 {
			close(b.still)
		}
	}
	return b.still
}

// release lets the bot work again. Word is what it is told of it.
func (b *baton) release(word string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.held {
		return false
	}
	b.held, b.halt = false, make(chan struct{})
	b.times, b.word = b.times+1, word
	close(b.free)
	return true
}

func (b *baton) isHeld() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.held
}

// since returns what a conversation that knows of some times was not told, and how
// many there are.
func (b *baton) since(times int) (string, int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.times == times {
		return "", times
	}
	return b.word, b.times
}

func (b *baton) mayAsk() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.asks
}

func (b *baton) letAsk(may bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.asks = may
}

// whose is what the server says of the environment of this bot.
type whose struct {
	Mark      string       `json:"mark"`
	Has       bool         `json:"has"`
	BotCanAsk bool         `json:"bot_can_ask"`
	State     string       `json:"state"`
	Ended     string       `json:"ended"`
	Note      string       `json:"note"`
	Answers   []handAnswer `json:"answers"`
}

// handAnswer is what the person said of something that the bot asked them to do.
type handAnswer struct {
	ID      string `json:"id"`
	Room    string `json:"room_id"`
	Message string `json:"message_id"`
	Thread  string `json:"thread_id"`
	Text    string `json:"text"`
	Answer  string `json:"answer"` // done, not or late
	Note    string `json:"note"`
}

// followTurns follows whose turn it is until ctx ends. What it starts goes on until
// work does.
func (b *bot) followTurns(ctx, work context.Context) {
	first := sync.OnceFunc(func() { close(b.baton.loaded) })
	defer first()
	mark := ""
	for {
		pause := lookAgain
		now, err := b.whose(ctx, mark)
		switch {
		case err == nil && now.Mark != mark:
			b.baton.letAsk(now.Has && now.BotCanAsk)
			first()
			if err = b.pass(ctx, work, now); err == nil {
				mark = now.Mark
			} else if ctx.Err() == nil {
				b.cli.warn("ahoy: could not say that the bot stopped: %s\n", err)
				pause = cancelAgain // the person is waiting for it
			}
		case err != nil:
			pause = tryAgain
			if isStatus(err, http.StatusNotFound) {
				pause = lookPlace // a server from before there were turns
			}
		}
		first()
		if b.cli.Wait(ctx, pause) != nil {
			return
		}
	}
}

func (b *bot) whose(ctx context.Context, have string) (whose, error) {
	var now whose
	server, err := b.relay.server()
	if err != nil {
		return now, err
	}
	return now, server.call(ctx, http.MethodGet, "/mcp/turn?run="+url.QueryEscape(b.runID)+"&have="+url.QueryEscape(have), nil, &now)
}

func (b *bot) sayTurn(ctx context.Context, what map[string]any) error {
	server, err := b.relay.server()
	if err != nil {
		return err
	}
	return server.call(ctx, http.MethodPut, "/mcp/turn", what, nil)
}

// pass gives the turn to the person, or takes it back.
func (b *bot) pass(ctx, work context.Context, now whose) error {
	if now.State == turnOfBot {
		if b.baton.release(wordOf(now)) {
			b.tell(ctx, false)
		}
		for _, a := range now.Answers {
			b.acted(work, a)
		}
		return nil
	}
	still := b.baton.hold()
	b.tell(ctx, false)
	late := time.NewTimer(cmp.Or(b.cli.StopIn, stopLimit))
	defer late.Stop()
	select {
	case <-still:
	case <-late.C:
		b.cli.warn("ahoy: the program of the bot did not stop when it was told to, so it is ended and starts again\n")
		b.h.stop()
		select {
		case <-still:
		case <-ctx.Done():
			return ctx.Err()
		}
	case <-ctx.Done():
		return ctx.Err()
	}
	if now.State != turnStopping {
		return nil
	}
	err := b.sayTurn(ctx, map[string]any{"do": "stopped", "run": b.runID})
	if isStatus(err, http.StatusConflict) {
		return nil // they called it off, or it took too long: the next look says so
	}
	return err
}

// wordOf is what the bot is told of the turn of its person.
func wordOf(now whose) string {
	out := "The person in charge of you had the control of what you share with them, such as your browser, and you have it again. It may not be as you left it: look at it before you do anything else."
	switch now.Ended {
	case endedTime:
		out += " Their time ended by itself: nobody confirmed that anything was finished."
	case endedGiven:
		if now.Note != "" {
			out += " They say:\n\n" + now.Note
		}
	}
	return out
}

// await begins to work once it is the turn of the bot. What it returns is closed
// when it has to stop.
func (b *bot) await(ctx context.Context, t *conversation) (<-chan struct{}, error) {
	for waited := false; ; waited = true {
		halt, wait := b.baton.enter()
		if wait == nil {
			if waited {
				b.h.diary.state(t.id, "", t.to, talkWorking)
			}
			return halt, nil
		}
		b.h.diary.state(t.id, "", t.to, talkQueued)
		select {
		case <-wait:
		case <-b.leaving:
			return nil, errLeft // it is still in the inbox
		case <-ctx.Done():
			return nil, errLeft
		}
	}
}

// while returns a context that also ends when something is closed.
func while(ctx context.Context, halt <-chan struct{}) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	go func() {
		select {
		case <-halt:
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}

// asksHere says whether the program of the bot may ask the person to do something
// from a conversation. Where someone is outside it may not: they could talk it
// into it, and it goes on with more tools than it has there.
func (b *bot) asksHere(t *conversation) bool {
	return t.to.Outside == "" && t.to.Draft == "" && b.baton.mayAsk()
}

// askPerson leaves something for the person in charge to do.
func (b *bot) askPerson(ctx context.Context, in *conversation, arguments json.RawMessage) map[string]any {
	var with struct {
		What string `json:"what"`
	}
	if json.Unmarshal(arguments, &with) != nil || strings.TrimSpace(with.What) == "" {
		return toolText("Say in what, what they have to do.", true)
	}
	about := in.attends()
	if !b.asksHere(in) || len(about) == 0 {
		return toolText("They were not asked: it cannot be asked for here. Say with reply what has to be done.", true)
	}
	err := b.sayTurn(ctx, map[string]any{"do": "ask", "room_id": in.to.Room, "thread_id": in.to.Thread, "message_id": about[len(about)-1], "text": with.What})
	var refused *apiError
	switch {
	case err == nil:
		return toolText("They were asked, and see it in this conversation. It is NOT done yet. Say in a few words, with reply, that you wait for them, and end: do not touch what you share with them, do not wait for it here and do not ask again. You are told here once they did it.", false)
	case errors.As(err, &refused) && refused.Status < http.StatusInternalServerError:
		return toolText("They were not asked: "+printable(refused.Message), true)
	}
	return toolText("They were not asked: Ahoy cannot take it right now. It may work later.", true)
}

// acted goes on with the conversation where the bot asked for something, now that
// the person said.
func (b *bot) acted(ctx context.Context, a handAnswer) {
	item := handsItem + a.ID
	heard := func() {
		if err := b.sayTurn(ctx, map[string]any{"do": "heard", "id": a.ID}); err != nil && !isStatus(err, http.StatusNotFound) {
			b.cli.warn("ahoy: could not say that an answer was read: %s\n", err)
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closing {
		return // the next one does it
	}
	if p, known := b.items[item]; known {
		if p == prepared { // the server did not hear that it is over
			b.turns.Go(heard)
		}
		return
	}
	b.items[item] = inHand
	what := received{item: item, message: a.Message, once: true, by: "You", then: heard}
	what.text = "You had asked the person in charge of you to do this:\n\n" + a.Text
	switch a.Answer {
	case "done":
		what.body = "Done: " + a.Text
		what.text += "\n\nThey say that it is done. Look at how it is before you go on with what you were doing, and answer with reply."
	case "late":
		what.body = "No answer: " + a.Text
		what.text += "\n\nThey did not answer in a day, so nobody waits for it any more. Go on without it if you can, and say with reply what was left undone."
	default:
		what.body = "Not done: " + a.Text
		what.text += "\n\nThey will not do it. Do not ask for the same again. Go on without it if you can, and answer with reply."
	}
	if a.Note != "" {
		what.body += "\n\n" + a.Note
		what.text += " They add:\n\n" + a.Note
	}
	b.queue(ctx, a.Room+"/"+a.Thread, answering{Room: a.Room, Thread: a.Thread}, what)
}
