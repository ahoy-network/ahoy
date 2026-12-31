package cli

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// claudeLine is what is read of a line of the log of a session of Claude Code.
type claudeLine struct {
	ID        string          `json:"uuid"`
	At        time.Time       `json:"timestamp"`
	Type      string          `json:"type"`
	Subtype   string          `json:"subtype"`
	Meta      bool            `json:"isMeta"`
	Summary   bool            `json:"isCompactSummary"`
	Sidechain bool            `json:"isSidechain"` // of an agent that this one started
	Failed    bool            `json:"isApiErrorMessage"`
	Origin    claudeOrigin    `json:"origin"`
	Millis    int64           `json:"durationMs"`
	AITitle   string          `json:"aiTitle"`
	Title     string          `json:"customTitle"`
	Queued    json.RawMessage `json:"attachment"`
	Message   struct {
		Model   string          `json:"model"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type claudeOrigin struct {
	Kind string `json:"kind"`
}

type claudeBlock struct {
	Type    string          `json:"type"`
	Text    string          `json:"text"`
	Name    string          `json:"name"`
	ID      string          `json:"id"`
	Input   map[string]any  `json:"input"`
	Call    string          `json:"tool_use_id"`
	IsError bool            `json:"is_error"`
	Content json.RawMessage `json:"content"` // of what a tool returned
}

const (
	claudeStopped  = "[Request interrupted by user"
	claudeRefused  = "The user doesn't want to proceed with this tool use"
	claudeOurTools = "mcp__plugin_ahoy_ahoy__"
)

var claudeTitles = map[string]string{
	"Bash": "description", "PowerShell": "description", "Agent": "description", "Task": "description",
	"Read": "file_path", "Edit": "file_path", "Write": "file_path", "NotebookEdit": "notebook_path",
	"WebFetch": "url", "Skill": "skill",
}

// claudeReader reads the log of one session of Claude Code.
type claudeReader struct {
	gist
	named bool             // by the person
	turn  time.Time        // when the current one started; zero between two
	open  map[string]entry // tools in use
}

func newClaudeReader() logReader { return &claudeReader{open: map[string]entry{}} }

func (*claudeReader) known(line []byte) bool {
	return bytes.Contains(line, []byte(`"type":"`)) || bytes.Contains(line, []byte(`"parentUuid":`))
}

func (r *claudeReader) read(raw []byte, _ int64) []entry {
	head := raw[:min(len(raw), 200)]
	if !bytes.Contains(raw, []byte(`"uuid":"`)) && !bytes.Contains(head, []byte(`-title"`)) {
		return nil // what the program keeps for itself, which may be long
	}
	var l claudeLine
	if json.Unmarshal(raw, &l) != nil || l.Sidechain || len(l.ID) > maxTitle {
		return nil
	}
	switch l.Type {
	case "custom-title":
		r.title, r.named = line(l.Title), l.Title != ""
		return nil
	case "ai-title":
		if !r.named {
			r.title = line(l.AITitle)
		}
		return nil
	}
	if l.ID == "" {
		return nil
	}
	e := entry{ID: l.ID, At: l.At}
	switch l.Type {
	case "user":
		if l.Meta || l.Summary {
			return nil // the program's own words to the model
		}
		return r.heard(e, l.Origin.Kind, claudeBlocks(l.Message.Content))
	case "attachment": // what was said in the middle of a turn
		var queued struct {
			Type   string          `json:"type"`
			Prompt json.RawMessage `json:"prompt"`
			Origin claudeOrigin    `json:"origin"`
		}
		if json.Unmarshal(l.Queued, &queued) != nil || queued.Type != "queued_command" {
			return nil
		}
		return r.heard(e, queued.Origin.Kind, claudeBlocks(queued.Prompt))
	case "assistant":
		blocks := claudeBlocks(l.Message.Content)
		switch {
		case l.Failed:
			text, _ := claudeText(blocks)
			e.State, e.Text = "failed", line(text)
			return r.ended(e, 0)
		case l.Message.Model == "<synthetic>":
			return nil // nothing that the model said
		}
		return r.answered(e, blocks)
	case "system":
		if l.Subtype == "turn_duration" {
			e.State = "done"
			return r.ended(e, l.Millis)
		}
	}
	return nil
}

// claudeBlocks reads a content, which may be only a text.
func claudeBlocks(raw json.RawMessage) []claudeBlock {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return []claudeBlock{{Type: "text", Text: text}}
	}
	var blocks []claudeBlock
	if json.Unmarshal(raw, &blocks) != nil {
		return nil
	}
	return blocks
}

// claudeText returns what blocks say, without what the program adds, and how
// many images they have.
func claudeText(blocks []claudeBlock) (string, int) {
	var texts []string
	images := 0
	for _, b := range blocks {
		switch b.Type {
		case "text":
			if !strings.HasPrefix(b.Text, "<system-reminder>") {
				texts = append(texts, b.Text)
			}
		case "image":
			images++
		}
	}
	return strings.TrimSpace(strings.Join(texts, "\n\n")), images
}

// heard is what reaches the model that it did not say: of the person, of a
// tool or of the program.
func (r *claudeReader) heard(e entry, from string, blocks []claudeBlock) []entry {
	var out []entry
	for _, b := range blocks {
		if b.Type == "tool_result" {
			out = append(out, r.used(e.At, b)...)
		}
	}
	if len(out) > 0 {
		return out
	}
	text, images := claudeText(blocks)
	switch {
	case strings.HasPrefix(text, claudeStopped) && from == "":
		e.State = "stopped"
		return r.ended(e, 0)
	case from == "task-notification":
		if holdsWakeText(text) {
			e.Kind = "woken"
		} else if e.Kind, e.Text = "note", line(tagged(text, "summary")); e.Text == "" {
			return nil
		}
	case from == "plugin":
		message, wrote, ok := directIn(text)
		if !ok {
			return nil
		}
		e.Kind, e.Message = "said", message
		e.Text, e.Cut = clip(wrote, maxText)
	case from == "human", from == "" && !strings.HasPrefix(text, "<"):
		if name := tagged(text, "command-name"); name != "" && strings.HasPrefix(text, "<command-") {
			text = strings.TrimSpace(name + " " + tagged(text, "command-args"))
		}
		if text == "" && images == 0 {
			return nil
		}
		e.Kind, e.Images = "said", images
		e.Text, e.Cut = clip(text, maxText)
	default:
		return nil
	}
	if r.turn.IsZero() {
		r.turn = e.At
	}
	return []entry{e}
}

// tagged returns what a text has in a tag, or the empty string.
func tagged(text, tag string) string {
	_, rest, _ := strings.Cut(text, "<"+tag+">")
	in, _, ok := strings.Cut(rest, "</"+tag+">")
	if !ok {
		return ""
	}
	return strings.TrimSpace(in)
}

// answered leaves out what the agent thought.
func (r *claudeReader) answered(e entry, blocks []claudeBlock) []entry {
	var tools []entry
	for _, b := range blocks {
		if b.Type != "tool_use" {
			continue
		}
		name := b.Name
		if own, ok := strings.CutPrefix(name, claudeOurTools); ok {
			name = "mcp__ahoy__" + own
		}
		tool := entry{
			ID: e.ID + "." + strconv.Itoa(len(tools)), At: e.At, Kind: "tool",
			Tool: line(name), Text: toolTitle(claudeTitles, b.Name, b.Input), State: "running",
		}
		r.open[b.ID] = tool
		tools = append(tools, tool)
	}
	text, _ := claudeText(blocks)
	if text == "" {
		return tools
	}
	e.Kind = "answer"
	e.Text, e.Cut = clip(text, maxText)
	r.answer, r.since = e.Text, e.At
	return append([]entry{e}, tools...)
}

func (r *claudeReader) used(at time.Time, b claudeBlock) []entry {
	e, ok := r.open[b.Call]
	if !ok {
		return nil // it started before what was read
	}
	delete(r.open, b.Call)
	e.State, e.Millis = "done", max(at.Sub(e.At).Milliseconds(), 0)
	if b.IsError {
		e.State = "failed"
		if text, _ := claudeText(claudeBlocks(b.Content)); strings.HasPrefix(text, claudeRefused) {
			e.State = "stopped"
		}
	}
	return []entry{e}
}

func (r *claudeReader) ended(e entry, millis int64) []entry {
	var out []entry
	for call, tool := range r.open {
		tool.State = "stopped"
		out = append(out, tool)
		delete(r.open, call)
	}
	if millis == 0 && !r.turn.IsZero() {
		millis = e.At.Sub(r.turn).Milliseconds()
	}
	r.turn = time.Time{}
	e.Kind, e.Millis = "end", max(millis, 0)
	return append(out, e)
}
