package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// maxNoted and maxDiary are how many entries a diary keeps, and how many
	// bytes of them. The oldest go first.
	maxNoted = 1000
	maxDiary = 8 << 20
	// maxOutput is how many bytes are kept of what a tool was given, and of what
	// it returned.
	maxOutput = 16 << 10
)

// What a bot does in a conversation.
const (
	talkIdle    = ""
	talkQueued  = "queued"
	talkWorking = "working"
)

// ownReply is how programs call the tool with which a bot answers. What it said
// is an entry of its own, so the web leaves out this one.
var ownReply = regexp.MustCompile(`^(Tool: )?(mcp__|mcp\.)?ahoy(__|: |/|\.)reply$`)

// talk is a conversation of a bot, as the person in charge sees it.
type talk struct {
	ID     string    `json:"id"`
	Title  string    `json:"title"`
	Room   string    `json:"room,omitempty"`
	Thread string    `json:"thread,omitempty"`
	State  string    `json:"state,omitempty"`
	Since  time.Time `json:"since"`
}

// diary is what a bot did since it started, for the person in charge to look
// at. It is only in memory, and leaves it only while they look.
type diary struct {
	mu      sync.Mutex
	now     func() time.Time
	last    int // the last change
	made    int // the last entry
	size    int
	dropped bool
	entries []*noted
	talks   []*notedTalk
	turns   map[string]*turnNotes // by session of the program
}

type noted struct {
	entry
	changed int
	gone    bool // it was dropped, and nobody sees it any more
}

func (n *noted) size() int { return 200 + len(n.Text) + len(n.Input) + len(n.Output) }

type notedTalk struct {
	talk
	changed int
}

// turnNotes is what is known of a turn while it runs.
type turnNotes struct {
	talk    string
	tools   map[string]*noted
	open    *noted // the text being written, which its next piece goes on with
	message string // the one it is of, if the program says it
}

func newDiary() *diary {
	return &diary{now: func() time.Time { return time.Now().UTC() }, turns: map[string]*turnNotes{}}
}

// add notes an entry of a conversation. The caller holds the lock.
func (d *diary) add(talk string, e entry) *noted {
	d.made++
	e.ID, e.Talk = fmt.Sprintf("e%d", d.made), talk
	if e.At.IsZero() {
		e.At = d.now()
	}
	n := &noted{entry: e}
	d.entries = append(d.entries, n)
	d.size += n.size()
	d.touch(n)
	return n
}

func (d *diary) touch(n *noted) {
	d.last++
	n.changed = d.last
}

// change alters an entry. The caller holds the lock.
func (d *diary) change(n *noted, with func(e *entry)) {
	if n.gone {
		return
	}
	before := n.size()
	with(&n.entry)
	d.size += n.size() - before
	d.touch(n)
}

// trim drops the oldest entries that do not fit, and the conversations of which
// nothing is left. The caller holds the lock.
func (d *diary) trim() {
	over := 0
	for ; len(d.entries)-over > maxNoted || (d.size > maxDiary && over < len(d.entries)-1); over++ {
		d.size -= d.entries[over].size()
		d.entries[over].gone = true
	}
	if over == 0 {
		return
	}
	d.dropped = true
	d.entries = slices.Clone(d.entries[over:])
	left := map[string]bool{}
	for _, n := range d.entries {
		left[n.Talk] = true
	}
	d.talks = slices.DeleteFunc(d.talks, func(t *notedTalk) bool { return t.State == talkIdle && !left[t.ID] })
}

// state says what the bot does in a conversation, which it may not know yet.
func (d *diary) state(id, title string, to answering, state string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	i := slices.IndexFunc(d.talks, func(t *notedTalk) bool { return t.ID == id })
	if i < 0 {
		title, _ = clip(title, maxTitle)
		d.talks = append(d.talks, &notedTalk{talk: talk{ID: id, Title: title, Room: to.Room, Thread: to.Thread, State: "new"}})
		i = len(d.talks) - 1
	}
	t := d.talks[i]
	if t.State == state {
		return
	}
	d.last++
	t.State, t.Since, t.changed = state, d.now(), d.last
}

// asked notes what the bot is about to answer.
func (d *diary) asked(talk string, batch []received) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, r := range batch {
		text, cut := clip(r.body, maxText)
		by, _ := clip(r.by, maxTitle)
		d.add(talk, entry{Kind: "said", By: by, Text: text, Cut: cut})
	}
	d.trim()
}

// note adds something that happened in a conversation.
func (d *diary) note(talk, kind, text string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	text, cut := clip(text, maxText)
	d.add(talk, entry{Kind: kind, Text: text, Cut: cut})
	d.trim()
}

// follow takes what a session of the program says as part of a conversation,
// until leave. Outside of a turn a program may repeat what is already known, as
// when it opens an earlier session.
func (d *diary) follow(session, talk string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.turns[session] = &turnNotes{talk: talk, tools: map[string]*noted{}}
}

func (d *diary) leave(session string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	t := d.turns[session]
	if t == nil {
		return
	}
	delete(d.turns, session)
	for _, n := range t.tools {
		if n.State == "running" {
			d.change(n, func(e *entry) { e.State = "stopped" })
		}
	}
}

// ended notes how a turn went.
func (d *diary) ended(talk string, began time.Time, err error, stopped bool) {
	e := entry{Kind: "end", State: "done", Millis: time.Since(began).Milliseconds()}
	switch {
	case stopped:
		e.State = "stopped"
	case err != nil:
		e.State, e.Text = "failed", line(err.Error())
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.add(talk, e)
	d.trim()
}

// acpUpdate is what a program tells of a turn, as far as it is shown.
type acpUpdate struct {
	What      string          `json:"sessionUpdate"`
	Message   string          `json:"messageId"`
	Content   json.RawMessage `json:"content"` // of a text one, of a tool several
	Tool      string          `json:"toolCallId"`
	Title     string          `json:"title"`
	Status    string          `json:"status"`
	RawInput  json.RawMessage `json:"rawInput"`
	RawOutput json.RawMessage `json:"rawOutput"`
}

// update notes what the program says while it works.
func (d *diary) update(session string, raw json.RawMessage) {
	var u acpUpdate
	if json.Unmarshal(raw, &u) != nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	t := d.turns[session]
	if t == nil {
		return
	}
	switch u.What {
	case "agent_message_chunk":
		d.write(t, "answer", u)
	case "agent_thought_chunk":
		d.write(t, "thought", u)
	case "tool_call", "tool_call_update":
		t.open = nil
		d.tool(t, u)
	default:
		return
	}
	d.trim()
}

func (d *diary) write(t *turnNotes, kind string, u acpUpdate) {
	var content struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(u.Content, &content) != nil || content.Text == "" {
		return
	}
	if t.open == nil || t.open.Kind != kind || t.message != u.Message {
		if strings.TrimSpace(content.Text) == "" {
			return
		}
		t.open, t.message = d.add(t.talk, entry{Kind: kind}), u.Message
	}
	if t.open.Cut {
		return
	}
	d.change(t.open, func(e *entry) { e.Text, e.Cut = clip(e.Text+content.Text, maxText) })
}

func (d *diary) tool(t *turnNotes, u acpUpdate) {
	if u.Tool == "" {
		return
	}
	n := t.tools[u.Tool]
	if n == nil {
		n = d.add(t.talk, entry{Kind: "tool", State: "running"})
		t.tools[u.Tool] = n
	}
	d.change(n, func(e *entry) {
		if u.Title != "" {
			e.Tool, e.Text = "", line(u.Title)
			// A tool of MCP has no title in most programs, only its name, and
			// perhaps what it is used on.
			if strings.HasPrefix(e.Text, "mcp__") {
				name, on, _ := strings.Cut(e.Text, " ")
				e.Tool, e.Text = strings.TrimSuffix(name, ":"), strings.TrimSpace(on)
			}
			if ownReply.MatchString(u.Title) {
				e.Tool, e.Text = "mcp__ahoy__reply", ""
			}
		}
		if in := readable(u.RawInput); in != "" {
			e.Input, _ = clipped(in)
		}
		out := outputOf(u.Content)
		if out == "" {
			out = readable(u.RawOutput)
		}
		if out != "" {
			e.Output, _ = clipped(out)
		}
		switch u.Status {
		case "completed":
			e.State = "done"
		case "failed":
			e.State = "failed"
		}
		if e.State != "running" && e.Millis == 0 {
			e.Millis = d.now().Sub(e.At).Milliseconds()
		}
	})
}

// clipped cuts what a tool was given or returned, and says so.
func clipped(s string) (string, bool) {
	out, cut := clip(s, maxOutput)
	if cut {
		out += "\n…"
	}
	return out, cut
}

// readable is a value of JSON as a person reads it; empty when it says nothing.
func readable(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	switch string(raw) {
	case "", "null", "{}", "[]":
		return ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var out bytes.Buffer
	if json.Indent(&out, raw, "", "  ") != nil {
		return ""
	}
	return out.String()
}

// outputOf is what a tool returned, or changed in a file.
func outputOf(raw json.RawMessage) string {
	var parts []struct {
		Type    string `json:"type"`
		Content struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Path string `json:"path"`
		Old  string `json:"oldText"`
		New  string `json:"newText"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return ""
	}
	var out []string
	for _, p := range parts {
		switch {
		case p.Type == "diff":
			out = append(out, p.Path+"\n"+marked("- ", p.Old)+marked("+ ", p.New))
		case p.Type != "content":
		case p.Content.Type == "text":
			out = append(out, unfenced(p.Content.Text))
		case p.Content.Type != "":
			out = append(out, "["+p.Content.Type+"]")
		}
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// unfenced takes away the block of code that some programs put around the whole
// of what a tool returned.
func unfenced(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	last := len(lines) - 1
	fence := lines[last]
	if last < 1 || len(fence) < 3 || strings.Trim(fence, "`") != "" ||
		!strings.HasPrefix(lines[0], fence) || strings.Contains(lines[0][len(fence):], "`") {
		return text
	}
	for _, l := range lines[1:last] {
		if strings.HasPrefix(l, fence) {
			return text // more than one block
		}
	}
	return strings.Join(lines[1:last], "\n")
}

func marked(mark, text string) string {
	if text == "" {
		return ""
	}
	return mark + strings.ReplaceAll(strings.TrimSuffix(text, "\n"), "\n", "\n"+mark) + "\n"
}

// look returns a function that says what changed since it was last called,
// starting with the last entries.
func (d *diary) look(entries int) func() []sessionUpdate {
	seen, begun := 0, false
	return func() []sessionUpdate {
		d.mu.Lock()
		defer d.mu.Unlock()
		if begun && d.last == seen {
			return nil
		}
		from := d.entries
		if over := len(from) - entries; !begun && over > 0 {
			from = from[over:]
		}
		var found []entry
		for _, n := range from {
			if n.changed > seen {
				found = append(found, n.entry)
			}
		}
		out := batches(found)
		for _, t := range d.talks {
			if t.changed > seen {
				out[0].Talks = append(out[0].Talks, t.talk)
			}
		}
		if !begun {
			out[0].Reset, out[0].More = true, d.dropped || len(from) < len(d.entries)
		}
		seen, begun = d.last, true
		return out
	}
}
