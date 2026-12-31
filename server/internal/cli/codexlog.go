package cli

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// codexLine is what is read of a line of the log of a thread of Codex. The
// messages, and the tools that ended, are items. A tool that starts is only in
// what the model asked for. Threads of older versions say the messages as events.
type codexLine struct {
	At      time.Time `json:"timestamp"`
	Type    string    `json:"type"`
	Payload struct {
		Type string `json:"type"`

		// Of an item that is complete.
		Item codexItem `json:"item"`

		// Of a tool that the model asks for, and of its answer.
		Call      string `json:"call_id"`
		Name      string `json:"name"`
		Namespace string `json:"namespace"`
		Arguments string `json:"arguments"`

		// Of a message in an older thread.
		Message     string            `json:"message"`
		Images      []json.RawMessage `json:"images"`
		LocalImages []json.RawMessage `json:"local_images"`

		// Of the end of a turn.
		Millis int64 `json:"duration_ms"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	} `json:"payload"`
}

type codexItem struct {
	Type    string `json:"type"`
	ID      string `json:"id"`
	Text    string `json:"text"`
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`

	Status   string `json:"status"`
	Duration *struct {
		Secs  int64 `json:"secs"`
		Nanos int64 `json:"nanos"`
	} `json:"duration"`
	Server  string                     `json:"server"`
	Tool    string                     `json:"tool"`
	Path    string                     `json:"path"`
	Changes map[string]json.RawMessage `json:"changes"`
	Action  struct {
		URL string `json:"url"`
	} `json:"action"`
	Commands []struct {
		Type string `json:"type"`
		Name string `json:"name"`
	} `json:"parsed_cmd"`
}

// codexScript is the tool that runs a script of the model.
const codexScript = "exec"

// codexReader reads the log of one thread of Codex.
type codexReader struct {
	gist
	tools map[string]entry // by call
}

func newCodexReader() logReader { return &codexReader{tools: map[string]entry{}} }

func (*codexReader) known(line []byte) bool {
	return bytes.Contains(line, []byte(`"timestamp":"`)) && bytes.Contains(line, []byte(`"type":"`))
}

func (r *codexReader) read(line []byte, place int64) []entry {
	head := line[:min(len(line), 200)]
	if !bytes.Contains(head, []byte(`"type":"event_msg"`)) && !bytes.Contains(head, []byte(`"type":"response_item"`)) {
		return nil // what the program keeps for itself, which may be long
	}
	var l codexLine
	if json.Unmarshal(line, &l) != nil {
		return nil
	}
	e := entry{ID: strconv.FormatInt(place, 10), At: l.At}
	p := l.Payload
	switch l.Type + " " + p.Type {
	case "event_msg item_completed":
		return r.completed(e, p.Item)
	case "event_msg user_message":
		return r.said(e, p.Message, len(p.Images)+len(p.LocalImages))
	case "event_msg agent_message":
		return r.answered(e, p.Message)
	case "event_msg task_complete", "event_msg turn_complete":
		e.State = "done"
		if p.Error != nil {
			e.State, e.Text = "failed", errorTitle(p.Error.Message)
		}
		return r.ended(e, p.Millis)
	case "event_msg turn_aborted":
		e.State = "stopped"
		return r.ended(e, p.Millis)
	case "response_item function_call", "response_item custom_tool_call":
		if p.Call == "" {
			return nil
		}
		e.Kind, e.State, e.Tool = "tool", "running", codexTool(p.Namespace, p.Name)
		if e.Tool == "view_image" {
			var args struct {
				Path string `json:"path"`
			}
			if json.Unmarshal([]byte(p.Arguments), &args) == nil {
				e.Text = fileTitle(args.Path)
			}
		}
		r.tools[p.Call] = e
		return []entry{e}
	case "response_item function_call_output", "response_item custom_tool_call_output":
		tool, ok := r.tools[p.Call]
		if !ok || tool.State != "running" {
			return nil // it started before what was read, or its item said how it went
		}
		tool.State, tool.Millis = "done", max(l.At.Sub(tool.At).Milliseconds(), 0)
		r.tools[p.Call] = tool
		return []entry{tool}
	}
	return nil
}

// completed leaves out what the agent thought, and what the program tells the
// model by itself.
func (r *codexReader) completed(e entry, item codexItem) []entry {
	switch item.Type {
	case "UserMessage", "AgentMessage":
		var texts []string
		images := 0
		for _, part := range item.Content {
			switch strings.ToLower(part.Type) {
			case "text":
				texts = append(texts, part.Text)
			case "image", "local_image":
				images++
			}
		}
		text := strings.Join(texts, "\n\n")
		if item.Type == "UserMessage" {
			return r.said(e, text, images)
		}
		return r.answered(e, text)
	case "Plan":
		return r.answered(e, item.Text)
	}
	name, title := item.use()
	if name == "" || item.ID == "" {
		return nil
	}
	tool, ok := r.tools[item.ID]
	if !ok {
		tool = r.scripted(e)
		tool.Kind, tool.Tool = "tool", name
	}
	if title != "" {
		tool.Text = title
	}
	switch item.Status {
	case "failed":
		tool.State = "failed"
	case "declined":
		tool.State = "stopped"
	default:
		tool.State = "done"
	}
	if d := item.Duration; d != nil {
		tool.Millis = max(d.Secs*1000+d.Nanos/1e6, 0)
	}
	r.tools[item.ID] = tool
	return []entry{tool}
}

// scripted returns the place of a tool that was not asked for by itself. Codex
// lets its models write a script that uses tools, which have only their item:
// the first one takes the place of the script.
func (r *codexReader) scripted(e entry) entry {
	for call, script := range r.tools {
		if script.Tool == codexScript && script.State == "running" {
			delete(r.tools, call)
			return script
		}
	}
	return e
}

// use returns the tool that an item is of, and what it was used on. What a
// command runs is not told: only the file, when all it does is read one.
func (i codexItem) use() (name, title string) {
	switch i.Type {
	case "CommandExecution":
		if len(i.Commands) == 1 && i.Commands[0].Type == "read" {
			title = fileTitle(i.Commands[0].Name)
		}
		return "exec_command", title
	case "FileChange":
		if len(i.Changes) == 1 {
			for path := range i.Changes {
				title = fileTitle(path)
			}
		} else if len(i.Changes) > 1 {
			title = strconv.Itoa(len(i.Changes)) + " files"
		}
		return "apply_patch", title
	case "McpToolCall":
		return codexTool("mcp__"+i.Server, i.Tool), ""
	case "DynamicToolCall":
		return line(i.Tool), ""
	case "WebSearch":
		return "web_search", siteTitle(i.Action.URL)
	case "ImageView":
		return "view_image", fileTitle(i.Path)
	}
	return "", ""
}

// codexTool names the tools of MCP servers as the other programs do.
func codexTool(namespace, name string) string {
	if strings.HasPrefix(namespace, "mcp__") {
		name = namespace + "__" + name
	}
	return line(name)
}

func (r *codexReader) said(e entry, text string, images int) []entry {
	text = strings.TrimSpace(text)
	message, wrote, direct := directIn(text)
	if direct {
		e.Message, text = message, wrote
	}
	switch {
	case !direct && isWakeText(text):
		e.Kind = "woken"
	case text == "" && images == 0 && !direct:
		return nil
	default:
		e.Kind, e.Images = "said", images
		e.Text, e.Cut = clip(text, maxText)
	}
	return []entry{e}
}

func (r *codexReader) answered(e entry, text string) []entry {
	if text = strings.TrimSpace(text); text == "" {
		return nil
	}
	e.Kind = "answer"
	e.Text, e.Cut = clip(text, maxText)
	r.answer, r.since = e.Text, e.At
	return []entry{e}
}

func (r *codexReader) ended(e entry, millis int64) []entry {
	var out []entry
	for call, tool := range r.tools {
		if tool.State == "running" {
			tool.State = "stopped"
			r.tools[call] = tool
			out = append(out, tool)
		}
	}
	e.Kind, e.Millis = "end", max(millis, 0)
	return append(out, e)
}

// errorTitle takes the message out of an error that Codex keeps as the model's
// server sent it.
func errorTitle(s string) string {
	var sent struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(s), &sent) == nil && sent.Error.Message != "" {
		s = sent.Error.Message
	}
	return line(s)
}

// codexLog returns the log of a thread of Codex, or the empty string. Going back
// in a thread starts another log for it, so the one in use is the last written.
func (c *CLI) codexLog(thread string) string {
	if thread == "" {
		return ""
	}
	root := filepath.Join(c.codexHome(), "sessions")
	found, _ := fs.Glob(os.DirFS(root), "*/*/*/rollout-*-"+thread+"*.jsonl")
	var last string
	var at time.Time
	for _, name := range found {
		path := filepath.Join(root, filepath.FromSlash(name))
		if info, err := os.Stat(path); err == nil && (last == "" || info.ModTime().After(at)) {
			last, at = path, info.ModTime()
		}
	}
	return last
}
