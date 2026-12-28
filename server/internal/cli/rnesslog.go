package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// maxText is how many bytes of one text are sent, and maxTitle of a line.
	maxText  = 64 << 10
	maxTitle = 200
	// firstLook is how much of the end of a log is read at first. Logs reach
	// hundreds of megabytes, so no more than lastLook is ever read back.
	firstLook = 1 << 20
	lastLook  = 64 << 20
	// readAtOnce is how much a log may grow between two looks before it is
	// started again from its end.
	readAtOnce = 64 << 20
)

var errLog = errors.New("the session cannot be read")

// entry is one line of what the person sees of a session.
type entry struct {
	ID     string    `json:"id"`
	Kind   string    `json:"kind"`
	At     time.Time `json:"at"`
	Text   string    `json:"text,omitempty"`
	Cut    bool      `json:"cut,omitempty"`
	Images int       `json:"images,omitempty"`
	Tool   string    `json:"tool,omitempty"`
	State  string    `json:"state,omitempty"`
	Millis int64     `json:"ms,omitempty"`
}

// rnessEvent is what is read of a line of the log of a session of rness.
type rnessEvent struct {
	ID     string    `json:"id"`
	At     time.Time `json:"at"`
	Type   string    `json:"type"`
	Title  string    `json:"title"`
	Intent string    `json:"intent"`
	Source *struct {
		Kind string `json:"kind"`
	} `json:"source"`
	Content []struct {
		Kind string         `json:"kind"`
		Text string         `json:"text"`
		Call string         `json:"call"`
		Name string         `json:"name"`
		Args map[string]any `json:"args"`
	} `json:"content"`
	Call         string          `json:"call"`
	IsError      bool            `json:"is_error"`
	Millis       int64           `json:"duration_ms"`
	Outcome      json.RawMessage `json:"outcome"` // a word of a turn, an object of an attempt
	Presentation struct {
		Outcome  string `json:"outcome"`
		ExitCode *int   `json:"exit_code"`
	} `json:"presentation"`
}

// rnessLog follows the log of one session of rness. It is a format of that
// program's own: what it does not know, it skips.
type rnessLog struct {
	path    string
	offset  int64 // up to where it was read
	started bool  // from the first line

	title  string
	answer string           // the last one
	since  time.Time        // of the last answer
	failed string           // why the last request to the model did not work
	turn   time.Time        // when the current one started
	open   map[string]entry // tools in use
}

// openRnessLog reads the last entries of a session, and whether there are more
// before them.
func openRnessLog(path string, entries int) (*rnessLog, []entry, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, false, errLog
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, nil, false, errLog
	}
	for look := int64(firstLook); ; look *= 4 {
		look = min(look, lastLook)
		from := max(info.Size()-look, 0)
		raw := make([]byte, info.Size()-from)
		if _, err := f.ReadAt(raw, from); err != nil && !errors.Is(err, io.EOF) {
			return nil, nil, false, errLog
		}
		l := &rnessLog{path: path, offset: from, started: from == 0, open: map[string]entry{}}
		if from > 0 { // in the middle of a line
			cut := bytes.IndexByte(raw, '\n') + 1
			raw, l.offset = raw[cut:], from+int64(cut)
		}
		found, known := l.take(raw)
		if len(found) < entries && from > 0 && look < lastLook {
			continue
		}
		if !known && len(bytes.TrimSpace(raw)) > 0 {
			return nil, nil, false, errLog
		}
		more := !l.started
		if over := len(found) - entries; over > 0 {
			found, more = found[over:], true
		}
		return l, found, more, nil
	}
}

// next returns what was added since. It is errLog when the file is not the one
// it was.
func (l *rnessLog) next() ([]entry, error) {
	f, err := os.Open(l.path)
	if err != nil {
		return nil, errLog
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || info.Size() < l.offset || info.Size()-l.offset > readAtOnce {
		return nil, errLog
	}
	raw := make([]byte, info.Size()-l.offset)
	if n, err := f.ReadAt(raw, l.offset); err != nil && !errors.Is(err, io.EOF) {
		return nil, errLog
	} else {
		raw = raw[:n]
	}
	found, _ := l.take(raw)
	return found, nil
}

// take reads the whole lines of raw, the next ones of the log. It reports
// whether any was an event.
func (l *rnessLog) take(raw []byte) ([]entry, bool) {
	raw = raw[:bytes.LastIndexByte(raw, '\n')+1]
	l.offset += int64(len(raw))
	var out []entry
	at, known := map[string]int{}, false // where each entry is in out
	for line := range bytes.Lines(raw) {
		known = known || bytes.Contains(line[:min(len(line), 200)], []byte(`"type":"`))
		if !shown(line) {
			continue
		}
		var ev rnessEvent
		if json.Unmarshal(line, &ev) != nil || ev.ID == "" || len(ev.ID) > maxTitle {
			continue
		}
		for _, e := range l.entries(ev) {
			if i, ok := at[e.ID]; ok {
				out[i] = e
				continue
			}
			at[e.ID] = len(out)
			out = append(out, e)
		}
	}
	return out, known
}

// shown tells by its start whether a line may have something to show: most do
// not, and are long.
func shown(line []byte) bool {
	head := line[:min(len(line), 200)]
	for _, t := range []string{"user/message", "assistant/message", "assistant/attempt", "tool/result", "turn/started", "turn/ended", "session/title"} {
		if bytes.Contains(head, []byte(`"type":"`+t+`"`)) {
			return true
		}
	}
	return false
}

func (l *rnessLog) entries(ev rnessEvent) []entry {
	switch ev.Type {
	case "session/title":
		l.title = line(ev.Title)
	case "turn/started":
		l.turn, l.failed = ev.At, ""
	case "assistant/attempt":
		var outcome struct {
			Kind    string `json:"kind"`
			Message string `json:"message"`
		}
		if json.Unmarshal(ev.Outcome, &outcome) == nil && outcome.Kind == "error" {
			l.failed = line(outcome.Message)
		}
	case "user/message":
		return l.said(ev)
	case "assistant/message":
		return l.answered(ev)
	case "tool/result":
		return l.used(ev)
	case "turn/ended":
		return l.ended(ev)
	}
	return nil
}

func (l *rnessLog) said(ev rnessEvent) []entry {
	e := entry{ID: ev.ID, At: ev.At, Kind: "said"}
	var texts []string
	for _, part := range ev.Content {
		switch part.Kind {
		case "text":
			texts = append(texts, part.Text)
		case "image":
			e.Images++
		}
	}
	text := strings.TrimSpace(strings.Join(texts, "\n\n"))
	switch {
	case ev.Source != nil && ev.Source.Kind == "job_completion":
		e.Kind, e.Text, e.Images = "note", line(text), 0
	case ev.Source != nil && ev.Source.Kind != "external_prompt", ev.Intent == "inject":
		return nil // the program's own words to the model
	case isWakeText(text):
		e.Kind = "woken"
	default:
		e.Text, e.Cut = clip(text, maxText)
	}
	if e.Kind != "woken" && e.Text == "" && e.Images == 0 {
		return nil
	}
	return []entry{e}
}

// answered leaves out what the agent thought.
func (l *rnessLog) answered(ev rnessEvent) []entry {
	var texts []string
	var tools []entry
	for _, part := range ev.Content {
		switch part.Kind {
		case "text":
			texts = append(texts, part.Text)
		case "tool_use":
			// Some models number their calls again in each answer.
			id := ev.ID + "." + strconv.Itoa(len(tools))
			tool := entry{ID: id, At: ev.At, Kind: "tool", Tool: line(part.Name), Text: toolTitle(part.Name, part.Args), State: "running"}
			l.open[part.Call] = tool
			tools = append(tools, tool)
		}
	}
	text := strings.TrimSpace(strings.Join(texts, "\n\n"))
	if text == "" {
		return tools
	}
	e := entry{ID: ev.ID, At: ev.At, Kind: "answer"}
	e.Text, e.Cut = clip(text, maxText)
	l.answer, l.since = e.Text, ev.At
	return append([]entry{e}, tools...)
}

func (l *rnessLog) used(ev rnessEvent) []entry {
	e, ok := l.open[ev.Call]
	if !ok {
		return nil // it started before what was read
	}
	delete(l.open, ev.Call)
	e.State, e.Millis = "done", max(ev.Millis, 0)
	switch {
	case ev.Presentation.Outcome == "cancelled":
		e.State = "stopped"
	case ev.IsError, ev.Presentation.ExitCode != nil && *ev.Presentation.ExitCode != 0:
		e.State = "failed"
	}
	return []entry{e}
}

func (l *rnessLog) ended(ev rnessEvent) []entry {
	var out []entry
	for call, e := range l.open {
		e.State = "stopped"
		out = append(out, e)
		delete(l.open, call)
	}
	end := entry{ID: ev.ID, At: ev.At, Kind: "end", State: "done"}
	switch string(ev.Outcome) {
	case `"cancelled"`:
		end.State = "stopped"
	case `"failed"`:
		end.State, end.Text = "failed", l.failed
	}
	if !l.turn.IsZero() {
		end.Millis = max(ev.At.Sub(l.turn).Milliseconds(), 0)
	}
	return append(out, end)
}

// titleOf is the argument that says what each tool is used for. A tool that is
// not here has no title: what looks like one may be what it writes or asks.
var titleOf = map[string]string{
	"Bash": "description", "Read": "path", "Edit": "path", "Write": "path",
	"read_image": "file_path", "web_fetch": "url", "skill": "name",
}

func toolTitle(tool string, args map[string]any) string {
	key := titleOf[tool]
	s, _ := args[key].(string)
	switch key {
	case "path", "file_path":
		if s == "" {
			return ""
		}
		return line(filepath.Base(s))
	case "url":
		u, err := url.Parse(s)
		if err != nil {
			return ""
		}
		return line(u.Hostname()) // the rest may hold a secret
	}
	return line(s)
}

// line returns the first line of a text, not too long.
func line(s string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	out, cut := clip(strings.TrimSpace(first), maxTitle)
	if cut {
		out += "…"
	}
	return out
}

// clip cuts a text to so many bytes, between two characters.
func clip(s string, size int) (string, bool) {
	s = strings.ToValidUTF8(s, "\uFFFD")
	if len(s) <= size {
		return s, false
	}
	for size > 0 && !utf8.RuneStart(s[size]) {
		size--
	}
	return s[:size], true
}
