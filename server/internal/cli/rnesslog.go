package cli

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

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

// rnessReader reads the log of one session of rness.
type rnessReader struct {
	gist
	failed string           // why the last request to the model did not work
	turn   time.Time        // when the current one started
	open   map[string]entry // tools in use
}

func newRnessReader() logReader { return &rnessReader{open: map[string]entry{}} }

func (*rnessReader) known(line []byte) bool { return bytes.Contains(line, []byte(`"type":"`)) }

func (l *rnessReader) read(line []byte, _ int64) []entry {
	if !shown(line) {
		return nil
	}
	var ev rnessEvent
	if json.Unmarshal(line, &ev) != nil || ev.ID == "" || len(ev.ID) > maxTitle {
		return nil
	}
	return l.entries(ev)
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

func (l *rnessReader) entries(ev rnessEvent) []entry {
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

func (l *rnessReader) said(ev rnessEvent) []entry {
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
		if message, wrote, ok := directIn(text); ok {
			e.Message, text = message, wrote
		}
		e.Text, e.Cut = clip(text, maxText)
	}
	if e.Kind != "woken" && e.Text == "" && e.Images == 0 && e.Message == "" {
		return nil
	}
	return []entry{e}
}

// answered leaves out what the agent thought.
func (l *rnessReader) answered(ev rnessEvent) []entry {
	var texts []string
	var tools []entry
	for _, part := range ev.Content {
		switch part.Kind {
		case "text":
			texts = append(texts, part.Text)
		case "tool_use":
			// Some models number their calls again in each answer.
			id := ev.ID + "." + strconv.Itoa(len(tools))
			tool := entry{ID: id, At: ev.At, Kind: "tool", Tool: line(part.Name), Text: toolTitle(rnessTitles, part.Name, part.Args), State: "running"}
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

func (l *rnessReader) used(ev rnessEvent) []entry {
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

func (l *rnessReader) ended(ev rnessEvent) []entry {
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

var rnessTitles = map[string]string{
	"Bash": "description", "Read": "path", "Edit": "path", "Write": "path",
	"read_image": "file_path", "web_fetch": "url", "skill": "name",
}

// toolTitle takes the title of a tool from its argument in titles, the one that
// says what it is used for. A tool that is not there has none: what looks like
// one may be what it writes or asks.
func toolTitle(titles map[string]string, tool string, args map[string]any) string {
	key := titles[tool]
	s, _ := args[key].(string)
	switch key {
	case "path", "file_path", "notebook_path":
		return fileTitle(s)
	case "url":
		return siteTitle(s)
	}
	return line(s)
}
