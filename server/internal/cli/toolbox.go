package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	replyTool      = "reply"
	readThreadTool = "read_thread"
	// maxCall is the longest message read from the program of a bot.
	maxCall = 8 << 20

	codeInvalidParams = -32602
)

// notForBots are the tools of the server that a bot has no use for: it is
// always the same agent, and what it is sent comes to it in the prompt.
var notForBots = []string{"whoami", "attach_workspace", "detach_workspace", "create_workspace", "inbox", "prepare_reply"}

// ownTools are those that no connector brings.
var ownTools = []string{readThreadTool, downloadTool, uploadTool}

// replyDefinition asks Claude Code, which hides the tools of MCP servers until
// its model looks for them, to show this one from the start. Others ignore it.
var replyDefinition = json.RawMessage(`{"name":"reply","title":"Reply","description":"Send your answer to the conversation you are in. It is the only way for people to read you: what you write outside of it is seen by nobody. If the result says waits_for_owner, a person has to approve it: do not send it again.","inputSchema":{"type":"object","properties":{"text":{"type":"string","description":"what to say; it may be left out when there are files"},"files":{"type":"array","items":{"type":"string"},"description":"ids that upload_file returned, up to 10"}},"additionalProperties":false},"annotations":{"readOnlyHint":false,"destructiveHint":false,"openWorldHint":true},"_meta":{"anthropic/alwaysLoad":true}}`)

// readHereDefinition takes the place of read_thread where someone is outside.
var readHereDefinition = json.RawMessage(`{"name":"read_thread","title":"Read this conversation","description":"Read what was said before in this conversation, oldest first.","inputSchema":{"type":"object","properties":{"before":{"type":"integer","description":"only replies before this seq"},"limit":{"type":"integer","description":"how many replies to return"}}},"annotations":{"readOnlyHint":true}}`)

const toolsGuide = `These tools are how you take part in Ahoy, where a team talks. Answer the conversation you are in with reply: people do not see what you write outside of it. The other tools read other conversations and write in them, as far as the person in charge of you allows.`

// answering is what a reply needs to know of a conversation.
type answering struct {
	Room   string
	Thread string // empty in a direct message
	Draft  string // set when a person asked for a draft of their own answer
	// Outside is who is outside of Ahoy in the thread. What they write reaches the
	// model, so there it only gets tools of that thread, unless the person in
	// charge trusts it: it cannot be talked into telling them what others said.
	Outside string
}

// how tells the model how its answer is read. outward is the tool that answers
// who is outside, if it has one.
func (a answering) how(outward string) string {
	switch {
	case a.Outside == "":
		return "Answer with the reply tool of ahoy. Nobody reads what you write outside of it."
	case outward == "":
		return "You cannot answer " + a.Outside + ": tell your team with the reply tool of ahoy what they should know, and they decide. Nobody reads what you write outside of it."
	}
	return "Answer " + a.Outside + " with the " + outward + " tool of ahoy. What you say with reply is only for your team, and " + a.Outside + " does not see it. Nobody reads what you write outside of them."
}

// Marks of the server on the tools of connectors, and what it is told with them.
const (
	connectorMark = "ahoy/connector"
	repliesMark   = "ahoy/replies"
	attendingMark = "ahoy/messages"
	roomMark      = "ahoy/room"
	callMark      = "ahoy/call"
)

// use is a call to a tool of the server. The messages say which conversation it
// is made in: the model neither says nor chooses it.
type use struct {
	tool     string
	with     json.RawMessage
	messages []string
	room     string // empty for a draft, which is in no room
	key      string // the same one again is the same call
}

// connectorTools returns, by name, the tools that connectors bring to a
// conversation, and whether each one answers who is outside.
func connectorTools(tools []json.RawMessage) map[string]bool {
	out := map[string]bool{}
	for _, raw := range tools {
		var tool struct {
			Name string         `json:"name"`
			Meta map[string]any `json:"_meta"`
		}
		if json.Unmarshal(raw, &tool) == nil && tool.Meta[connectorMark] != nil {
			out[tool.Name] = tool.Meta[repliesMark] == true
		}
	}
	return out
}

// toolbox serves the tools of a bot to its program, on this machine only. Each
// conversation has a secret of its own, so a reply cannot go to another one.
type toolbox struct {
	list func(ctx context.Context, messages []string) ([]json.RawMessage, error)
	// run calls a tool of the server or of this program, and returns the result
	// as the protocol has it.
	run func(ctx context.Context, u use) (json.RawMessage, error)
	// of returns the conversation of a secret.
	of func(secret string) (*conversation, bool)
	// said hears each reply that the server took, or will; nil when nobody does.
	said func(in *conversation, text string, files int)
	// missed returns what was said in a conversation that its model may not have
	// read, to read it before it answers, or the empty string.
	missed func(in *conversation) string
	// trusts reports whether the person in charge gives the bot, with someone
	// outside, what it has with the team; nil is that they do not.
	trusts func() bool
	// lent returns one of the tools that the bot was given, or nil. Each has an
	// address of its own here.
	lent func(id string) *gadget
	// asks says whether the person in charge may be asked to do something from a
	// conversation, and ask does it; nil when nobody may.
	asks func(in *conversation) bool
	ask  func(ctx context.Context, in *conversation, arguments json.RawMessage) map[string]any

	url string
}

// serve listens until ctx ends.
func (t *toolbox) serve(ctx context.Context) error {
	at, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	t.url = "http://" + at.Addr().String() + "/mcp"
	server := &http.Server{Handler: t, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = server.Serve(at) }()
	context.AfterFunc(ctx, func() { _ = server.Close() })
	return nil
}

// ServeHTTP answers one message, as the protocol lets a server without sessions.
func (t *toolbox) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	secret, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	in, ok := t.of(secret)
	if !ok {
		http.Error(w, "no conversation has that secret", http.StatusUnauthorized)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "this server opens no stream of its own", http.StatusMethodNotAllowed)
		return
	}
	var m struct {
		rpc
		Params json.RawMessage `json:"params"`
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxCall))
	if err != nil || json.Unmarshal(raw, &m) != nil {
		http.Error(w, "not a JSON-RPC message", http.StatusBadRequest)
		return
	}
	if !m.isCall() {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	answer := map[string]any{"jsonrpc": "2.0", "id": m.ID}
	var result any
	if id, other := strings.CutPrefix(r.URL.Path, "/mcp/tools/"); !other {
		result, err = t.answer(r.Context(), in, m.Method, m.Params)
	} else if g := t.borrow(in, id); g != nil {
		result, err = g.answer(r.Context(), in, m.Method, m.Params)
	} else {
		err = errors.New("the bot does not have that tool any more")
	}
	if err != nil {
		code := codeUnavailable
		if errors.Is(err, errNoMethod) {
			code = codeMethodNotFound
		} else if errors.Is(err, errParams) {
			code = codeInvalidParams
		}
		answer["error"] = map[string]any{"code": code, "message": printable(err.Error())}
	} else {
		answer["result"] = result
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(answer)
}

// confined reports whether only what is of its thread is there.
func (t *toolbox) confined(in *conversation) bool {
	return in.to.Outside != "" && (t.trusts == nil || !t.trusts())
}

// borrow returns a tool that the bot was given, if it may be used in that
// conversation.
func (t *toolbox) borrow(in *conversation, id string) *gadget {
	if t.lent == nil || t.confined(in) {
		return nil
	}
	return t.lent(id)
}

var (
	errNoMethod = errors.New("the server does not have that method")
	errParams   = errors.New("the parameters are not the ones of the method")
)

func (t *toolbox) answer(ctx context.Context, in *conversation, method string, params json.RawMessage) (any, error) {
	switch method {
	case "initialize":
		var hello struct {
			Version string `json:"protocolVersion"`
		}
		if json.Unmarshal(params, &hello) != nil || hello.Version == "" {
			return nil, errParams
		}
		return map[string]any{
			"protocolVersion": hello.Version, "capabilities": map[string]any{"tools": map[string]any{}},
			"serverInfo": map[string]any{"name": "ahoy", "version": Version}, "instructions": toolsGuide,
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		tools, err := t.list(ctx, in.attends())
		if err != nil {
			return nil, err
		}
		if t.confined(in) {
			brought := connectorTools(tools)
			tools = slices.DeleteFunc(tools, func(raw json.RawMessage) bool {
				_, ok := brought[nameOf(raw)]
				return !ok
			})
			tools = append(tools, replyDefinition, readHereDefinition)
			return map[string]any{"tools": append(tools, fileTools...)}, nil
		}
		own := []json.RawMessage{replyDefinition}
		if t.asks != nil && t.asks(in) {
			own = append(own, askDefinition)
		}
		return map[string]any{"tools": append(own, tools...)}, nil
	case "tools/call":
		var call struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if json.Unmarshal(params, &call) != nil {
			return nil, errParams
		}
		result, err := t.call(ctx, in, call.Name, call.Arguments)
		if err != nil {
			return toolText(printable(err.Error()), true), nil
		}
		return result, nil
	}
	return nil, errNoMethod
}

func toolText(text string, failed bool) map[string]any {
	return map[string]any{"isError": failed, "content": []any{map[string]any{"type": "text", "text": text}}}
}

func (t *toolbox) call(ctx context.Context, in *conversation, tool string, arguments json.RawMessage) (json.RawMessage, error) {
	if slices.Contains(notForBots, tool) {
		return nil, errors.New("there is no tool " + tool)
	}
	if tool == askTool && t.ask != nil {
		return json.Marshal(t.ask(ctx, in, arguments))
	}
	u := use{tool: tool, with: arguments, messages: in.attends(), room: in.to.Room}
	switch {
	case tool != replyTool && in.to.Outside != "":
		return t.here(ctx, in, u)
	case tool != replyTool:
		return t.run(ctx, u)
	}
	var said struct {
		Text  string   `json:"text"`
		Files []string `json:"files"`
	}
	if err := json.Unmarshal(arguments, &said); err != nil {
		return nil, errParams
	}
	if held := t.hold(in, tool); held != nil {
		return json.Marshal(held)
	}
	out := map[string]any{"body": said.Text}
	if len(said.Files) > 0 {
		out["files"] = said.Files
	}
	tool = "send_message"
	if in.to.Draft != "" {
		tool, out["id"] = "prepare_reply", in.to.Draft
	} else {
		out["room_id"], out["client_key"] = in.to.Room, uuid.NewString() // sending it again repeats nothing
		if in.to.Thread != "" {
			out["thread_id"] = in.to.Thread
		}
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	result, err := t.send(ctx, in, use{tool: tool, with: raw, room: in.to.Room})
	if failed, _ := outcome(result, err); !failed && t.said != nil {
		t.said(in, said.Text, len(said.Files))
	}
	return result, err
}

// hold gives back an answer whose writer may have missed something, with it.
func (t *toolbox) hold(in *conversation, tool string) map[string]any {
	if t.missed == nil {
		return nil
	}
	missed := t.missed(in)
	if missed == "" {
		return nil
	}
	return toolText("NOT sent yet, because this was said here while you worked:\n\n"+missed+"\n\nSend one answer to everything with "+tool+". If yours already takes it into account, send it again as it is.", false)
}

// send says something, and keeps it when the server cannot take it now.
func (t *toolbox) send(ctx context.Context, in *conversation, u use) (json.RawMessage, error) {
	result, err := t.run(ctx, u)
	switch failed, later := outcome(result, err); {
	case failed && later:
		in.keep(u)
		in.replied.Store(true)
		return json.Marshal(toolText("Ahoy cannot take it right now. It will be sent as soon as it can: do not send it again.", false))
	case !failed:
		in.replied.Store(true)
	}
	return result, err
}

// here calls a tool where someone is outside of Ahoy: only about that thread,
// unless the bot is trusted there.
func (t *toolbox) here(ctx context.Context, in *conversation, u use) (json.RawMessage, error) {
	tool, arguments, confined := u.tool, u.with, t.confined(in)
	switch {
	case !confined && slices.Contains(ownTools, tool):
		return t.run(ctx, u)
	case tool == readThreadTool:
		var page struct {
			Before int64 `json:"before,omitempty"`
			Limit  int   `json:"limit,omitempty"`
		}
		if len(arguments) > 0 && json.Unmarshal(arguments, &page) != nil {
			return nil, errParams
		}
		raw, err := json.Marshal(map[string]any{"room_id": in.to.Room, "message_id": in.to.Thread, "before": page.Before, "limit": page.Limit})
		if err != nil {
			return nil, err
		}
		result, err := t.run(ctx, use{tool: tool, with: raw, room: u.room})
		if err != nil {
			return nil, err
		}
		var read struct {
			Structured struct {
				Root    botMessage   `json:"root"`
				Replies []botMessage `json:"replies"`
			} `json:"structuredContent"`
		}
		if json.Unmarshal(result, &read) == nil {
			for _, m := range append(read.Structured.Replies, read.Structured.Root) {
				for _, f := range m.Files {
					in.may(f.ID)
				}
			}
		}
		return result, nil
	case tool == downloadTool:
		var file struct {
			ID string `json:"file_id"`
		}
		if json.Unmarshal(arguments, &file) != nil {
			return nil, errParams
		}
		if !in.has(file.ID) {
			return nil, errors.New("that file is not of this conversation")
		}
		return t.run(ctx, u)
	case isFileTool(tool):
		return t.run(ctx, u)
	}
	tools, err := t.list(ctx, u.messages)
	if err != nil {
		return nil, err
	}
	if replies, brought := connectorTools(tools)[tool]; replies {
		if held := t.hold(in, tool); held != nil {
			return json.Marshal(held)
		}
		u.key = uuid.NewString()
		return t.send(ctx, in, u)
	} else if brought || !confined {
		return t.run(ctx, u)
	}
	return nil, errors.New("there is no tool " + tool + " in a conversation with someone outside")
}

// isFileTool reports whether this program answers the tool, with files.
func isFileTool(name string) bool {
	return slices.ContainsFunc(fileTools, func(raw json.RawMessage) bool {
		return nameOf(raw) == name
	})
}

func nameOf(tool json.RawMessage) string {
	var is struct {
		Name string `json:"name"`
	}
	_ = json.Unmarshal(tool, &is)
	return is.Name
}

// outcome reports whether a call failed and, if so, whether the same one may
// work later.
func outcome(result json.RawMessage, err error) (failed, later bool) {
	if err != nil {
		var refused *apiError
		return true, !errors.As(err, &refused) || refused.Status >= http.StatusInternalServerError
	}
	var is struct {
		Error bool `json:"isError"`
		Meta  struct {
			Retry bool `json:"ahoy/retry"`
		} `json:"_meta"`
	}
	if json.Unmarshal(result, &is) != nil {
		return true, false
	}
	return is.Error, is.Meta.Retry
}

// forBots drops the tools that a bot has no use for.
func forBots(tools []json.RawMessage) []json.RawMessage {
	return slices.DeleteFunc(tools, func(raw json.RawMessage) bool {
		var tool struct {
			Name string `json:"name"`
		}
		return json.Unmarshal(raw, &tool) != nil || slices.Contains(notForBots, tool.Name)
	})
}
