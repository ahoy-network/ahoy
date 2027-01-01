// A whole agent in one file, without libraries. It has three parts: ACP, for
// `ahoy bot` to talk to it; MCP, to use the tools of Ahoy; and a loop that calls
// Claude until it has nothing else to do.
package main

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // the image has no time zones
)

const (
	maxCalls   = 50        // to the model, in a turn
	maxHistory = 400 << 10 // of a conversation, in bytes: what is older is forgotten
)

// --- The tools of this program ---

// Tool is something the model can do. Add yours here: it is a function.
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Schema      json.RawMessage `json:"input_schema"`
	run         func(ctx context.Context, input json.RawMessage) (string, error)
}

var own = []Tool{{
	Name:        "time_in",
	Description: "The date and time now in a place.",
	Schema:      json.RawMessage(`{"type":"object","properties":{"zone":{"type":"string","description":"such as America/Lima"}},"required":["zone"]}`),
	run: func(_ context.Context, input json.RawMessage) (string, error) {
		var in struct{ Zone string }
		if err := json.Unmarshal(input, &in); err != nil {
			return "", err
		}
		zone, err := time.LoadLocation(in.Zone)
		if err != nil {
			return "", err
		}
		return time.Now().In(zone).Format("Monday 2 January 2006, 15:04"), nil
	},
}}

// --- The loop ---

// Message is one of the conversation, as the API of Claude has it. What a person
// says is a text, and what tools answer, a list.
type Message struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

// turn answers what was said, and returns why it ended. A turn that fails leaves
// the conversation as it was, because `ahoy bot` tries it again.
func (s *session) turn(ctx context.Context, said string) (string, error) {
	tools := append([]Tool{}, own...)
	for _, server := range s.Servers {
		theirs, err := server.tools(ctx)
		if err != nil {
			return "", err
		}
		for _, t := range theirs { // two servers may call a tool the same
			if slices.ContainsFunc(tools, func(x Tool) bool { return x.Name == t.Name }) {
				t.Name = server.Name + "_" + t.Name
			}
			tools = append(tools, t)
		}
	}
	messages := append(s.Messages[:len(s.Messages):len(s.Messages)], Message{"user", encode(said)})
	s.begin()
	defer s.end()
	for range maxCalls {
		answer, err := callClaude(ctx, s.system, tools, messages)
		if err != nil {
			return "", err
		}
		switch answer.StopReason {
		case "max_tokens":
			return answer.StopReason, nil
		case "refusal": // it would refuse again, so it is said, and what was asked is forgotten
			_, err := runTool(ctx, tools, "reply", encode(map[string]string{"text": "I cannot help with that."}))
			return "end_turn", err
		}
		if len(answer.Content) > 0 {
			messages = append(messages, Message{"assistant", encode(answer.Content)})
		}
		if answer.StopReason != "tool_use" {
			if more := s.heard(true); len(more) > 0 { // it was told something else: it goes on
				messages = append(messages, Message{"user", encode(strings.Join(more, "\n\n"))})
				continue
			}
			s.Messages = recent(withoutThoughts(messages))
			return "end_turn", s.save()
		}
		var results []any
		for _, raw := range answer.Content {
			var use struct {
				Type, ID, Name string
				Input          json.RawMessage
			}
			if json.Unmarshal(raw, &use) != nil || use.Type != "tool_use" {
				continue
			}
			text, err := runTool(ctx, tools, use.Name, use.Input)
			if err != nil {
				text = err.Error()
			}
			results = append(results, map[string]any{"type": "tool_result", "tool_use_id": use.ID, "content": text, "is_error": err != nil})
		}
		for _, text := range s.heard(false) { // it reads it with what its tools answered
			results = append(results, map[string]any{"type": "text", "text": text})
		}
		messages = append(messages, Message{"user", encode(results)})
	}
	return "max_turn_requests", nil
}

// What people say while it works is steering: it goes in the turn that runs.

func (s *session) begin() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.working, s.told = true, nil
}

func (s *session) end() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.working = false
}

// steer adds something to the turn that runs, and reports whether one does.
func (s *session) steer(text string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.working {
		s.told = append(s.told, text)
	}
	return s.working
}

// heard returns what it was told since the last time. When last is true and
// there is nothing, the turn ends there: what comes later is not for it.
func (s *session) heard(last bool) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	told := s.told
	s.told = nil
	if last && len(told) == 0 {
		s.working = false
	}
	return told
}

// runTool is the place to ask for approval, or to write down what is done.
func runTool(ctx context.Context, tools []Tool, name string, input json.RawMessage) (string, error) {
	for _, t := range tools {
		if t.Name == name {
			return t.run(ctx, input)
		}
	}
	return "", errors.New("there is no tool " + name)
}

// withoutThoughts leaves out what the model thought. Claude takes it back only
// with the same tools, and those of a bot may change between two turns.
func withoutThoughts(messages []Message) []Message {
	out := slices.Clone(messages)
	for i, m := range out {
		var blocks []json.RawMessage
		if m.Role != "assistant" || json.Unmarshal(m.Content, &blocks) != nil {
			continue
		}
		out[i].Content = encode(slices.DeleteFunc(blocks, func(raw json.RawMessage) bool {
			var block struct{ Type string }
			return json.Unmarshal(raw, &block) == nil && strings.HasSuffix(block.Type, "thinking")
		}))
	}
	return slices.DeleteFunc(out, func(m Message) bool { return string(m.Content) == "[]" })
}

// recent drops the oldest turns of a conversation that is too long.
func recent(messages []Message) []Message {
	size, from := 0, len(messages)
	for i := len(messages) - 1; i >= 0; i-- {
		size += len(messages[i].Content)
		if size > maxHistory && from < len(messages) {
			break
		}
		if messages[i].Content[0] == '"' { // a turn starts with what someone says
			from = i
		}
	}
	return messages[from:]
}

// --- Claude ---

type answer struct {
	Content    []json.RawMessage `json:"content"`
	StopReason string            `json:"stop_reason"`
}

func callClaude(ctx context.Context, system string, tools []Tool, messages []Message) (answer, error) {
	body := encode(map[string]any{
		"model": cmp.Or(os.Getenv("ANTHROPIC_MODEL"), "claude-sonnet-5-5"), "max_tokens": 8192,
		"system": system, "tools": tools, "messages": messages,
		"cache_control": map[string]any{"type": "ephemeral"}, // what does not change is cheaper
	})
	for wait := time.Second; ; wait *= 2 {
		var out answer
		status, err := post(ctx, "https://api.anthropic.com/v1/messages", map[string]string{
			"x-api-key": os.Getenv("ANTHROPIC_API_KEY"), "anthropic-version": "2023-06-01",
		}, body, &out)
		busy := status == http.StatusTooManyRequests || status >= 500
		if err == nil || !busy || wait > 16*time.Second {
			return out, err
		}
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return out, ctx.Err()
		}
	}
}

// --- MCP: the tools that others serve ---

// Server is an MCP server over HTTP, as ACP names it.
type Server struct {
	Name    string `json:"name"`
	URL     string `json:"url"`
	Headers []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"headers"`
}

// tools asks for them on every turn, because they may change. The servers of
// `ahoy bot` keep no session and answer in one page, and this counts on it.
func (s Server) tools(ctx context.Context) ([]Tool, error) {
	if err := s.call(ctx, "initialize", map[string]any{
		"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "tiny", "version": "1"},
	}, nil); err != nil {
		return nil, err
	}
	var list struct {
		Tools []struct {
			Name, Description string
			InputSchema       json.RawMessage
		}
	}
	if err := s.call(ctx, "tools/list", map[string]any{}, &list); err != nil {
		return nil, err
	}
	var out []Tool
	for _, t := range list.Tools {
		out = append(out, Tool{t.Name, t.Description, t.InputSchema, func(ctx context.Context, input json.RawMessage) (string, error) {
			var result struct {
				Content []struct{ Text string }
				IsError bool
			}
			if err := s.call(ctx, "tools/call", map[string]any{"name": t.Name, "arguments": input}, &result); err != nil {
				return "", err
			}
			var text strings.Builder
			for _, c := range result.Content {
				text.WriteString(c.Text)
			}
			if result.IsError {
				return "", errors.New(text.String())
			}
			return text.String(), nil
		}})
	}
	return out, nil
}

func (s Server) call(ctx context.Context, method string, params, out any) error {
	headers := map[string]string{"Accept": "application/json, text/event-stream", "MCP-Protocol-Version": "2025-06-18"}
	for _, h := range s.Headers {
		headers[h.Name] = h.Value
	}
	var got struct {
		Result json.RawMessage
		Error  *rpcError
	}
	if _, err := post(ctx, s.URL, headers, encode(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params}), &got); err != nil {
		return err
	}
	if got.Error != nil {
		return got.Error
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(got.Result, out)
}

// --- ACP: how `ahoy bot` talks to this program ---

// session is a conversation: a thread or a direct message of Ahoy.
type session struct {
	Messages []Message
	Servers  []Server `json:"-"` // they have a secret, and are others each time
	system   string
	file     string
	cancel   context.CancelFunc

	mu      sync.Mutex
	working bool     // a turn runs
	told    []string // what was said in it, which the model has not read
}

func (s *session) save() error {
	if err := os.WriteFile(s.file+".new", encode(s), 0o600); err != nil {
		return err
	}
	return os.Rename(s.file+".new", s.file)
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return e.Message }

type agent struct {
	dir      string // where the conversations are kept
	mu       sync.Mutex
	sessions map[string]*session
}

// request has the parameters of every method that is used here.
type request struct {
	ID     json.RawMessage
	Method string
	Params struct {
		SessionID  string
		CWD        string
		MCPServers []Server
		Prompt     []struct{ Text string }
	}
}

func (r request) text() string {
	var said strings.Builder
	for _, part := range r.Params.Prompt {
		said.WriteString(part.Text)
	}
	return said.String()
}

func (a *agent) answer(r request) (any, error) {
	p := r.Params
	switch r.Method {
	case "initialize":
		return map[string]any{
			"protocolVersion": 1, "agentInfo": map[string]any{"name": "tiny", "version": "1"},
			"agentCapabilities": map[string]any{
				"mcpCapabilities":     map[string]any{"http": true},
				"sessionCapabilities": map[string]any{"resume": map[string]any{}, "close": map[string]any{}},
			},
			"_meta": map[string]any{"steering": map[string]any{"supported": true}},
		}, nil
	case "session/new", "session/resume":
		id := cmp.Or(p.SessionID, rand.Text())
		s := &session{Servers: p.MCPServers, system: instructions(p.CWD), file: filepath.Join(a.dir, filepath.Base(id)+".json"), cancel: func() {}}
		if p.SessionID != "" {
			raw, err := os.ReadFile(s.file)
			if err != nil {
				return nil, err
			}
			if err := json.Unmarshal(raw, s); err != nil {
				return nil, err
			}
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		a.sessions[id] = s
		return map[string]any{"sessionId": id}, nil
	case "session/prompt":
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		a.mu.Lock()
		s := a.sessions[p.SessionID]
		if s != nil {
			s.cancel = cancel
		}
		a.mu.Unlock()
		if s == nil {
			return nil, errors.New("there is no such session")
		}
		why, err := s.turn(ctx, r.text())
		if ctx.Err() != nil {
			why, err = "cancelled", nil
		}
		return map[string]any{"stopReason": why}, err
	case "_session/steering":
		a.mu.Lock()
		s := a.sessions[p.SessionID]
		a.mu.Unlock()
		if s != nil && s.steer(r.text()) {
			return map[string]any{"outcome": "injected"}, nil
		}
		return map[string]any{"outcome": "promptRequired", "reason": "noRunningTurn"}, nil
	case "session/cancel", "session/close":
		a.mu.Lock()
		defer a.mu.Unlock()
		if s := a.sessions[p.SessionID]; s != nil {
			s.cancel()
		}
		if r.Method == "session/close" { // it is on the disk, and may be resumed
			delete(a.sessions, p.SessionID)
		}
		return map[string]any{}, nil
	}
	return nil, &rpcError{-32601, "there is no method " + r.Method}
}

// instructions are AGENTS.md and the skills, which are few enough to go whole.
func instructions(dir string) string {
	files, _ := filepath.Glob(filepath.Join(dir, ".agents/skills/*/SKILL.md"))
	var out strings.Builder
	for _, file := range append([]string{filepath.Join(dir, "AGENTS.md")}, files...) {
		if raw, err := os.ReadFile(file); err == nil {
			fmt.Fprintf(&out, "# %s\n\n%s\n\n", file, raw)
		}
	}
	return out.String()
}

func main() {
	home, err := os.UserHomeDir()
	if err != nil {
		panic(err)
	}
	a := &agent{dir: filepath.Join(home, "sessions"), sessions: map[string]*session{}}
	if err := os.MkdirAll(a.dir, 0o700); err != nil {
		panic(err)
	}
	var out sync.Mutex
	for in := json.NewDecoder(os.Stdin); ; {
		var r request
		if in.Decode(&r) != nil {
			return // `ahoy bot` ended
		}
		go func() { // conversations go on at once
			result, err := a.answer(r)
			if len(r.ID) == 0 {
				return // a notification has no answer
			}
			message := map[string]any{"jsonrpc": "2.0", "id": r.ID, "result": result}
			if err != nil {
				fmt.Fprintln(os.Stderr, r.Method+":", err) // it is in the log of the bot
				refusal := &rpcError{-32603, err.Error()}
				errors.As(err, &refusal)
				delete(message, "result")
				message["error"] = refusal
			}
			out.Lock()
			defer out.Unlock()
			fmt.Printf("%s\n", encode(message))
		}()
	}
}

// --- What the three parts use ---

func encode(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err) // nothing here has what JSON cannot say
	}
	return raw
}

var client = &http.Client{Timeout: 10 * time.Minute}

// post sends JSON and reads JSON, which an MCP server may send as an event.
func post(ctx context.Context, url string, headers map[string]string, body []byte, out any) (int, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	r.Header.Set("Content-Type", "application/json")
	for name, value := range headers {
		r.Header.Set(name, value)
	}
	res, err := client.Do(r)
	if err != nil {
		return 0, err
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		return res.StatusCode, err
	}
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return res.StatusCode, &rpcError{-32000, "the key is wrong"} // what ACP says when one is not signed in
	case res.StatusCode >= 300:
		return res.StatusCode, fmt.Errorf("%s answered %d: %.500s", r.URL.Host, res.StatusCode, raw)
	}
	if strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		for in := bufio.NewReader(bytes.NewReader(raw)); ; {
			line, err := in.ReadString('\n')
			if data, ok := strings.CutPrefix(line, "data:"); ok && strings.Contains(data, `"id"`) {
				raw = []byte(data)
			}
			if err != nil {
				break
			}
		}
	}
	return res.StatusCode, json.Unmarshal(raw, out)
}
