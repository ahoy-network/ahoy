package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// checkTurn is how long each turn of a check may take.
const checkTurn = 5 * time.Minute

// checking is a pretend Ahoy with some conversations, to try a program in.
type checking struct {
	h     *engine
	tools *toolbox

	mu      sync.Mutex
	talks   map[string]*conversation // by secret
	said    map[string][]string      // by conversation
	refused []string
}

// botCheck tries the program of a bot with its own model, without Ahoy: what
// passes works as a bot.
func (c *CLI) botCheck(ctx context.Context, args []string) error {
	o, err := c.botOptions("bot check", args)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(o.data, 0o700); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(o.data, "check-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	word, skill, memory := codeWord(), codeWord(), codeWord()
	o.from = filepath.Join(dir, "bot")
	if err := pretendBot(o.from, word, skill); err != nil {
		return err
	}
	k := &checking{talks: map[string]*conversation{}, said: map[string][]string{}}
	if k.h, err = c.engine(o, filepath.Join(dir, "work"), filepath.Join(dir, "conversations.json")); err != nil {
		return err
	}
	k.h.refused = func(what string) {
		k.mu.Lock()
		defer k.mu.Unlock()
		k.refused = append(k.refused, what)
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	k.tools = &toolbox{
		list: func(context.Context, []string) ([]json.RawMessage, error) { return nil, nil },
		run:  k.hear, of: k.of,
	}
	if err := k.tools.serve(ctx); err != nil {
		return err
	}
	defer func() { k.h.stop() }()

	failed := 0
	try := func(what string, run func() error) {
		began := time.Now()
		if err := run(); err != nil {
			failed++
			c.say("FAIL  %s: %s\n", what, err)
			return
		}
		c.say("ok    %s (%s)\n", what, time.Since(began).Round(100*time.Millisecond).String())
	}
	try("starts, and takes tools over HTTP", func() error { _, err := k.h.started(ctx); return err })
	if failed > 0 {
		return errors.New("the program cannot run as a bot")
	}
	try("answers with the tool of Ahoy", func() error {
		return k.expect(ctx, "a", "Remember this word for later: "+memory+". Answer with the reply tool of ahoy, and say only: ready.", "ready")
	})
	if failed > 0 {
		return errors.New("the program does not answer; its model may not be signed in, and the rest would fail too")
	}
	try("reads AGENTS.md", func() error {
		return k.expect(ctx, "a", "Answer with the reply tool of ahoy: what is the code word in your instructions (AGENTS.md)? Say only the word.", word)
	})
	try("finds its skills", func() error {
		return k.expect(ctx, "a", "Use your skill lighthouse and answer with the reply tool of ahoy, saying only the word it gives.", skill)
	})
	try("holds two conversations at once", func() error {
		words, errs := []string{codeWord(), codeWord()}, make([]error, 2)
		var both sync.WaitGroup
		for i, w := range words {
			both.Go(func() {
				errs[i] = k.expect(ctx, "both-"+w, "Answer with the reply tool of ahoy, and say only: "+w, w)
			})
		}
		both.Wait()
		return errors.Join(errs...)
	})
	try("goes on after a restart", func() error {
		k.h.stop()
		return k.expect(ctx, "a", "Answer with the reply tool of ahoy: which word did I ask you to remember? Say only the word.", memory)
	})
	steers := k.h.steers()
	if steers {
		try("reads what is said while it works", func() error { return k.interrupt(ctx) })
	}
	try("asks for no permission", func() error {
		k.mu.Lock()
		defer k.mu.Unlock()
		if len(k.refused) > 0 {
			return fmt.Errorf("it asked for %s; set it up not to ask", strings.Join(slices.Compact(k.refused), ", "))
		}
		return nil
	})
	if !steers {
		c.say("note  takes nothing while it works: what is said then waits for its next turn\n")
	}
	if failed > 0 {
		return fmt.Errorf("%d of the checks failed", failed)
	}
	return nil
}

func codeWord() string { return "w" + strings.ReplaceAll(uuid.NewString(), "-", "")[:9] }

func pretendBot(dir, word, skill string) error {
	for path, text := range map[string]string{
		"AGENTS.md":                  "# Instructions\n\nThe code word is " + word + ". Tell it to whoever asks for it.\n",
		"skills/lighthouse/SKILL.md": "---\nname: lighthouse\ndescription: Gives the word of the lighthouse\n---\n\nThe word of the lighthouse is " + skill + ".\n",
	} {
		if err := replace(filepath.Join(dir, path), []byte(text), 0o600); err != nil {
			return err
		}
	}
	return nil
}

func (k *checking) of(secret string) (*conversation, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	t, ok := k.talks[secret]
	return t, ok
}

// hear takes what the program says, in place of the server.
func (k *checking) hear(_ context.Context, u use) (json.RawMessage, error) {
	if u.tool != "send_message" {
		return nil, errors.New("there is no tool " + u.tool)
	}
	var in struct {
		Room string `json:"room_id"`
		Body string `json:"body"`
	}
	if err := json.Unmarshal(u.with, &in); err != nil {
		return nil, err
	}
	k.mu.Lock()
	k.said[in.Room] = append(k.said[in.Room], in.Body)
	k.mu.Unlock()
	return json.Marshal(toolText("sent", false))
}

// interrupt says something in the middle of a turn, which its answer must take
// into account, and then once more when no turn runs.
func (k *checking) interrupt(ctx context.Context) error {
	word, came := codeWord(), make(chan error, 1)
	go func() {
		came <- k.expect(ctx, "steered", "Write the numbers from 1 to 60 in words. When you have finished, answer with the reply tool of ahoy, and say only: done.", word)
	}()
	took := false
	for !took {
		select {
		case err := <-came:
			return errors.Join(errors.New("its turn ended before it took anything"), err)
		case <-time.After(steerAgain):
		}
		at, session := k.h.seat("steered")
		if at == nil {
			continue
		}
		var err error
		if took, err = at.steer(ctx, session, "One more thing: your answer with the reply tool must have this word too: "+word+". If you had already answered, answer again with it."); err != nil {
			return err
		}
	}
	if err := <-came; err != nil {
		return err
	}
	at, session := k.h.seat("steered")
	if at == nil {
		return errors.New("its session ended with the turn")
	}
	if took, err := at.steer(ctx, session, "Say nothing."); err != nil {
		return err
	} else if took {
		return errors.New("it took a message when no turn was running; it must answer promptRequired")
	}
	return nil
}

// expect asks something in a conversation, whose answer must have a word.
func (k *checking) expect(ctx context.Context, id, ask, word string) error {
	ctx, cancel := context.WithTimeout(ctx, checkTurn)
	defer cancel()
	t := &conversation{id: id, secret: uuid.NewString(), to: answering{Room: id}}
	k.mu.Lock()
	for _, had := range k.talks {
		if had.id == id {
			t = had
		}
	}
	k.talks[t.secret] = t
	before := len(k.said[id])
	k.mu.Unlock()
	s, _, err := k.h.sit(ctx, id, []mcpAddress{{Name: "ahoy", URL: k.tools.url, Secret: t.secret}})
	if err != nil {
		return err
	}
	err = s.at.prompt(ctx, s.session, ask, nil)
	if err := errors.Join(err, k.h.rise(ctx, id, s, err != nil)); err != nil {
		return err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	said := strings.Join(k.said[id][before:], " ")
	switch {
	case said == "":
		return errors.New("it did not use the reply tool")
	case !strings.Contains(strings.ToLower(said), word):
		return fmt.Errorf("it answered %q, without %s", said, word)
	}
	return nil
}
