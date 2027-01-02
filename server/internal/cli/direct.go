package cli

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/google/uuid"
)

const (
	// maxReply is how many characters the server takes in a message.
	maxReply = 16000
	// lookBack is how many entries of the session are read at first to find a
	// message that it just took.
	lookBack = 200
	// stillFor is how many looks an agent has to be idle for what it was doing
	// to be over, whatever its session says.
	stillFor = 10
	// keptFor is how many looks an idle agent has to start with what it was given.
	keptFor = 3
)

// What the owner reads when a turn left no answer.
const (
	answerCut     = "\n\n… The rest is in the session."
	answerStopped = "I was stopped before I answered."
	answerFailed  = "Something went wrong before I could answer"
	answerClosed  = "The session was closed before I could answer."
	answerNone    = "I finished without anything to say."
	answerUnseen  = "I got this, but my session could not be read from here. Look at it there."
)

var errNotTaken = errors.New("the session did not take it")

// direct is what the owner of the agent wrote to it in Ahoy.
type direct struct {
	Item    string `json:"item"`
	Message string `json:"message"`
	Text    string `json:"text"`
	Files   []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"files"`
	Thread string `json:"thread"`
	// Steer says that it joins the turn that runs, instead of waiting for its end.
	Steer bool `json:"steer"`
}

// The line before what the owner wrote starts and ends with these, and has the
// id of the message after the start.
const (
	directStart = "[Ahoy message "
	directEnd   = "]\n\n"
)

// words are what the session is told. Those before the text say who wrote it
// and where the answer goes; they were chosen by trying them with real agents.
func (d direct) words() string {
	var b strings.Builder
	b.WriteString(directStart + d.Message + ". Your owner wrote what follows to you from Ahoy and is not at the terminal. " +
		"Answer as usual: the text that ends this turn reaches them in Ahoy by itself, so do not send it with send_message too. " +
		"Use send_message only to give them a file, or what you finish after this turn. " +
		"If you need to ask them something, ask it in that text, not with a tool that asks in the terminal.")
	if d.Steer {
		b.WriteString(" They chose not to wait until you end what you are doing: take it into account now, and go on with the rest unless it says otherwise. " +
			"One text at the end answers everything.")
	}
	for i, f := range d.Files {
		if i == 0 {
			b.WriteString(" It comes with files, which download_file saves:")
		} else {
			b.WriteString(",")
		}
		b.WriteString(" " + strconv.Quote(f.Name) + " (" + f.ID + ")")
	}
	if len(d.Files) > 0 {
		b.WriteString(".")
	}
	b.WriteString(directEnd + d.Text)
	return b.String()
}

// directIn returns the message of Ahoy that a text of a session is, and what
// its owner wrote.
func directIn(text string) (message, wrote string, ok bool) {
	rest, ok := strings.CutPrefix(text, directStart)
	if !ok {
		return "", "", false
	}
	message, _, _ = strings.Cut(rest, ".")
	// A message with only files has nothing after the line.
	line, wrote, _ := strings.Cut(rest+"\n\n", directEnd)
	if uuid.Validate(message) != nil || line == rest+"\n\n" {
		return "", "", false
	}
	return message, strings.TrimSpace(wrote), true
}

// takesDirect reports whether the person chose that what they write to their
// agent goes in its session.
func (c *CLI) takesDirect() bool {
	chosen, _ := c.settings()
	return chosen.Direct != nil && *chosen.Direct
}

// talker puts in a session what its owner wrote in Ahoy, and says there how the
// agent answered.
type talker struct {
	cli *CLI
	of  *talkers
	// give hands the text to the program, and returns the log of the session
	// that has it.
	give  func(ctx context.Context, text string) (log string, err error)
	read  func() logReader
	doing func() string
	// ready reports whether the program can be followed now; nil is always.
	ready func() bool

	// Of a program that may keep a message without starting with it. push starts
	// it, and reports whether the program still kept it. withdraw takes it back,
	// and reports whether it did.
	push     func(ctx context.Context, message string) (kept bool, err error)
	withdraw func(ctx context.Context, message string) bool
}

// talkers put in one session what its owner writes: in its turn, or in the
// middle of the one that runs.
type talkers struct {
	// to returns who gives one message. It is nil when the program cannot take
	// one that way.
	to func(now bool) *talker
	// steers reports whether it can take one in the middle of a turn.
	steers func() bool
	// refuse says that the program did not take a message.
	refuse func(message string, why error)
	// threads is where each message given was written.
	threads sync.Map
}

// now reports whether the owner may choose that what they write does not wait.
func (t *talkers) now() bool { return t != nil && t.steers() }

// notReached is what to do with a message that a program did not take, when it
// comes again by itself.
func (c *CLI) notReached(_ string, why error) {
	c.warn("ahoy: a message did not reach the session: %s\n", why)
}

// together reports whether one answer does for two messages: what ends the turn
// of both is said once in each place.
func (t *talkers) together(one, another string) bool {
	a, _ := t.threads.Load(one)
	b, ok := t.threads.Load(another)
	return ok && a == b
}

// canTake reports whether the program can take a message, which it may only know
// a moment after its chat attached.
func (t *talker) canTake(ctx context.Context) bool {
	if t == nil {
		return false
	}
	for range patience {
		if t.ready == nil || t.ready() {
			return true
		}
		if t.cli.Wait(ctx, lookShown) != nil {
			return false
		}
	}
	return false
}

// takenBy is where the plugin of rness says which session took what was at path.
func takenBy(path string) string { return path + ".by" }

// rnessNow is where the plugin of rness takes what joins the turn that runs: what
// is in the file of the notices may be waiting for the end of it.
func rnessNow(path string) string { return path + ".now" }

// rnessTalker gives it through a file, that of the notices or the one above. Its
// plugin leaves beside that file which session took it.
func (c *CLI) rnessTalker(path string, doing func() string) *talker {
	takenBy := takenBy(path)
	return &talker{cli: c, read: newRnessReader, doing: doing, give: func(ctx context.Context, text string) (string, error) {
		_ = os.Remove(takenBy)
		if err := c.wakeByFile(path)(ctx, text); err != nil {
			return "", err
		}
		raw, err := os.ReadFile(takenBy)
		_ = os.Remove(takenBy)
		session := strings.TrimSpace(string(raw))
		if err != nil || session == "" || filepath.Base(session) != session || strings.HasPrefix(session, ".") {
			return "", errNotTaken
		}
		return c.rnessSessions("").log(session), nil
	}}
}

// rnessTalkers are the two ways of rness. The second needs a plugin that looks for
// it, which one written by an older version does not.
func (c *CLI) rnessTalkers(path string, doing func() string, steers bool) *talkers {
	t := &talkers{steers: func() bool { return steers && c.takesDirect() }, refuse: c.notReached}
	t.to = func(now bool) *talker {
		if now && !steers {
			return nil
		}
		at := path
		if now {
			at = rnessNow(path)
		}
		one := c.rnessTalker(at, doing)
		one.of = t
		return one
	}
	return t
}

// take puts a message in the session and stays until it is answered. An error
// means that it is still to be given, which is only so while nothing shows that
// the session has it.
func (t *talker) take(ctx context.Context, server *api, d direct) error {
	log, err := t.give(ctx, d.words())
	if err != nil {
		return err
	}
	return t.stay(ctx, server, d, log)
}

// stay is the rest of take, once the program has the message.
func (t *talker) stay(ctx context.Context, server *api, d direct, log string) error {
	// It is confirmed once it is in the session: what is lost before comes again.
	answer, err := t.follow(ctx, log, d.Message, func() error {
		err := t.until(ctx, func(ctx context.Context) error {
			return server.call(ctx, http.MethodPost, "/mcp/wake", map[string]any{"items": []string{d.Item}}, nil)
		})
		if ctx.Err() == nil {
			return nil // refused: the answer closes it
		}
		return err
	})
	if errors.Is(err, errNotTaken) || err != nil && ctx.Err() == nil {
		return err
	}
	say := func(ctx context.Context) error {
		return server.call(ctx, http.MethodPost, "/mcp/answer", map[string]string{"item": d.Item, "text": answer}, nil)
	}
	if err == nil {
		err = t.until(ctx, say)
	}
	if ctx.Err() != nil {
		last, stop := context.WithTimeout(context.WithoutCancel(ctx), goodbye)
		defer stop()
		return say(last)
	}
	if err != nil {
		t.cli.warn("ahoy: an answer was not kept in Ahoy: %s\n", err)
	}
	return nil
}

// until repeats what the server could not do. What it refuses, it would refuse
// again.
func (t *talker) until(ctx context.Context, do func(context.Context) error) error {
	for {
		err := do(ctx)
		var refused *apiError
		if err == nil || errors.As(err, &refused) && refused.Status < http.StatusInternalServerError && refused.Status != http.StatusTooManyRequests {
			return err
		}
		if err := t.cli.Wait(ctx, tryAgain); err != nil {
			return err
		}
	}
}

// follow reads the session until the turn that a message started is over, and
// returns what to say of it. It calls taken when it sees the message there.
func (t *talker) follow(ctx context.Context, path, message string, taken func() error) (string, error) {
	var log *sessionLog
	turn, still := turn{message: message, together: t.together}, 0
	for {
		// Read before the log, which may say in between that the turn ended.
		idle := t.doing() == doingIdle
		var found []entry
		var err error
		if log == nil {
			log, found, _, err = openLog(path, lookBack, t.read)
		} else {
			found, err = log.next()
		}
		if err != nil {
			log = nil
		}
		before := turn.begun
		over := turn.hear(found)
		if turn.begun && !before {
			if err := taken(); err != nil {
				return answerClosed, err
			}
		}
		if over {
			return turn.answer(), nil
		}
		if still++; !idle {
			still = 0
		}
		if t.push != nil && !turn.begun && still >= keptFor {
			// It stays there for as long as the program keeps it.
			if kept, err := t.push(ctx, message); kept || err != nil {
				still = 0
			}
		}
		if still >= stillFor {
			if !turn.begun {
				// The program said that it has it. Giving it again could do twice
				// what it asks for.
				return answerUnseen, taken()
			}
			if turn.last != "" {
				return turn.answer(), nil // not every program says when a turn ended
			}
			return answerStopped, nil
		}
		if err := t.cli.Wait(ctx, lookShown); err != nil {
			if !turn.begun && t.takenBack(ctx, message) {
				return "", errNotTaken
			}
			if turn.joined {
				return "", err
			}
			return answerClosed, err
		}
	}
}

func (t *talker) together(one, another string) bool {
	return t.of != nil && t.of.together(one, another)
}

// takenBack reports whether the program that closes will not do later what it
// was given, so that the next session may.
func (t *talker) takenBack(ctx context.Context, message string) bool {
	if t.withdraw == nil {
		return true
	}
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), goodbye)
	defer stop()
	return t.withdraw(ctx, message)
}

// turn is what the agent does with one message.
type turn struct {
	message string
	// together reports whether what answers another message answers this one.
	together func(one, another string) bool
	begun    bool
	joined   bool // by a later message, which has the answer of both
	sent     bool // it used send_message
	last     string
	cut      bool
	used     map[string]bool // the tools, by entry
	end      entry
}

// hear reports whether the turn is over.
func (t *turn) hear(found []entry) bool {
	for _, e := range found {
		switch {
		case e.Kind == "said" && e.Message == t.message:
			*t = turn{message: t.message, together: t.together, begun: true, used: map[string]bool{}}
		case !t.begun:
		case e.Kind == "said" && e.Message != "":
			if t.last != "" { // it had answered, and goes on for the other one
				t.end = entry{Kind: "end", State: "done"}
				return true
			}
			t.joined = t.joined || t.together(t.message, e.Message)
		case e.Kind == "answer":
			t.last, t.cut = e.Text, e.Cut
		case e.Kind == "tool" && !t.used[e.ID]:
			// What it said before using something was not its answer. How a tool
			// went may come later, and says nothing of that.
			t.used[e.ID] = true
			t.last, t.cut = "", false
			t.sent = t.sent || strings.HasSuffix(e.Tool, "send_message")
		case e.Kind == "end":
			t.end = e
			return true
		}
	}
	return false
}

func (t *turn) answer() string {
	switch {
	case t.joined:
		return ""
	case t.end.State == "failed" && t.end.Text != "":
		return answerFailed + ": " + t.end.Text
	case t.end.State == "failed":
		return answerFailed + "."
	case t.end.State == "stopped":
		return answerStopped
	case t.last == "" && t.sent:
		return ""
	case strings.TrimSpace(t.last) == "":
		return answerNone
	}
	if said := []rune(t.last); t.cut || len(said) > maxReply {
		return string(said[:min(len(said), maxReply-len([]rune(answerCut)))]) + answerCut
	}
	return t.last
}
