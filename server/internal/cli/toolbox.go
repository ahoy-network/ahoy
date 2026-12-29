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
	replyTool = "reply"
	// maxCall is the longest message read from the program of a bot.
	maxCall = 8 << 20

	codeInvalidParams = -32602
)

// notForBots are the tools of the server that a bot has no use for: it is
// always the same agent, and what it is sent comes to it in the prompt.
var notForBots = []string{"whoami", "attach_workspace", "detach_workspace", "create_workspace", "inbox", "prepare_reply"}

// replyDefinition asks Claude Code, which hides the tools of MCP servers until
// its model looks for them, to show this one from the start. Others ignore it.
var replyDefinition = json.RawMessage(`{"name":"reply","title":"Reply","description":"Send your answer to the conversation you are in. It is the only way for people to read you: what you write outside of it is seen by nobody. If the result says waits_for_owner, a person has to approve it: do not send it again.","inputSchema":{"type":"object","properties":{"text":{"type":"string","description":"what to say, in Markdown; it may be left out when there are files"},"files":{"type":"array","items":{"type":"string"},"description":"ids that upload_file returned, up to 10"}},"additionalProperties":false},"annotations":{"readOnlyHint":false,"destructiveHint":false,"openWorldHint":true},"_meta":{"anthropic/alwaysLoad":true}}`)

const toolsGuide = `These tools are how you take part in Ahoy, where a team talks. Answer the conversation you are in with reply: people do not see what you write outside of it. The other tools read other conversations and write in them.`

// answering is what a reply needs to know of a conversation.
type answering struct {
	Room   string
	Thread string // empty in a direct message
	Draft  string // set when a person asked for a draft of their own answer
}

// toolbox serves the tools of a bot to its program, on this machine only. Each
// conversation has a secret of its own, so a reply cannot go to another one.
type toolbox struct {
	list func(ctx context.Context) ([]json.RawMessage, error)
	// run calls a tool of the server or of this program, and returns the result
	// as the protocol has it.
	run func(ctx context.Context, tool string, arguments json.RawMessage) (json.RawMessage, error)
	// of returns the conversation of a secret.
	of func(secret string) (*conversation, bool)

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
	result, err := t.answer(r.Context(), in, m.Method, m.Params)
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
		tools, err := t.list(ctx)
		if err != nil {
			return nil, err
		}
		return map[string]any{"tools": append([]json.RawMessage{replyDefinition}, tools...)}, nil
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
	if tool != replyTool {
		return t.run(ctx, tool, arguments)
	}
	var said struct {
		Text  string   `json:"text"`
		Files []string `json:"files"`
	}
	if err := json.Unmarshal(arguments, &said); err != nil {
		return nil, errParams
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
	result, err := t.run(ctx, tool, raw)
	switch failed, later := outcome(result, err); {
	case failed && later:
		in.keep(unsent{tool, raw})
		in.replied.Store(true)
		return json.Marshal(toolText("Ahoy cannot take it right now. It will be sent as soon as it can: do not send it again.", false))
	case !failed:
		in.replied.Store(true)
	}
	return result, err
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
