package gatewaymcp

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/gateway"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	// attendingMeta has the messages that whoever drives an agent gave it. With
	// them its model does not say, nor choose, whom a tool is used for.
	attendingMeta = "ahoy/messages"
	// roomMeta has the room that an agent works on, empty when it is in none. A
	// bot reads and writes from there as far as the person in charge lets it.
	roomMeta = "ahoy/room"
	// callMeta names a call, so that sending it again does nothing twice.
	callMeta = "ahoy/call"
	// connectorMeta marks the tools of connectors with the name of theirs, and
	// repliesMeta the ones that answer who is outside.
	connectorMeta = "ahoy/connector"
	repliesMeta   = "ahoy/replies"
)

// attending reads the messages of a request, and whether it has them.
func attending(meta mcp.Meta) ([]identity.MessageID, bool, error) {
	raw, told := meta[attendingMeta].([]any)
	out := make([]identity.MessageID, 0, len(raw))
	for _, x := range raw {
		text, _ := x.(string)
		id, err := identity.ParseMessageID(text)
		if err != nil {
			return nil, told, errx.Validation(attendingMeta + " has ids of messages")
		}
		out = append(out, id)
	}
	return out, told, nil
}

// spotOf reads where the program of a bot says that it is. One from before
// roomMeta only says the messages, and none of them with an answer.
func spotOf(meta mcp.Meta) (gateway.Spot, error) {
	messages, _, err := attending(meta)
	if err != nil {
		return gateway.Spot{}, err
	}
	at := gateway.Spot{}
	if len(messages) > 0 {
		at.Known, at.Message = true, messages[len(messages)-1]
	}
	raw, told := meta[roomMeta].(string)
	if at.Known = at.Known || told; raw == "" {
		return at, nil
	}
	if at.Room, err = identity.ParseRoomID(raw); err != nil {
		return gateway.Spot{}, errx.Validation(roomMeta + " has the id of a room")
	}
	return at, nil
}

// withConnectors adds the tools that the connectors of the agent bring. Of a
// plugin it is not known yet which chat asks, so it has none.
func (h *Handler) withConnectors(ctx context.Context, req mcp.Request, res mcp.Result) mcp.Result {
	list, ok := res.(*mcp.ListToolsResult)
	if !ok || pluginOf(req) != "" {
		return res
	}
	found, told, err := h.offered(ctx, req)
	if err != nil {
		h.log.Warn("tools of connectors not listed", "err", err)
		return res
	}
	out := *list
	for _, o := range found {
		if h.own[o.Name] {
			continue
		}
		tool, err := definitionOf(o, told)
		if err != nil {
			h.log.Warn("tool of a connector not listed", "tool", o.Name, "err", err)
			continue
		}
		out.Tools = append(out.Tools, tool)
	}
	return &out
}

func (h *Handler) offered(ctx context.Context, req mcp.Request) ([]notice.Offered, bool, error) {
	c, err := connection(req)
	if err != nil {
		return nil, false, err
	}
	agent, ok, err := h.commands.Speaker(ctx, c)
	if err != nil || !ok {
		return nil, false, err
	}
	var messages []identity.MessageID
	told := false
	if params, is := req.GetParams().(*mcp.ListToolsParams); is && params != nil {
		if messages, told, err = attending(params.Meta); err != nil {
			return nil, told, err
		}
	}
	if told && len(messages) == 0 {
		return nil, told, nil
	}
	found, err := h.queries.Tools(ctx, agent, messages)
	return found, told, err
}

// definitionOf is a tool as the protocol has it. Unless whoever drives the agent
// says which messages it attends to, the agent does.
func definitionOf(o notice.Offered, told bool) (*mcp.Tool, error) {
	schema := map[string]any{}
	if err := json.Unmarshal(o.Tool.Input, &schema); err != nil {
		return nil, err
	}
	if !told {
		properties, _ := schema["properties"].(map[string]any)
		if properties == nil {
			properties = map[string]any{}
		}
		properties[notice.MessageArgument] = map[string]any{"type": "string", "description": "id of the message you are attending to"}
		schema["properties"] = properties
		if o.Tool.For == notice.ForCustomer {
			required, _ := schema["required"].([]any)
			schema["required"] = append(required, notice.MessageArgument)
		}
	}
	meta := mcp.Meta{connectorMeta: o.Source.Name, "anthropic/alwaysLoad": true}
	if o.Replies() {
		meta[repliesMeta] = true
	}
	return &mcp.Tool{
		Name: o.Name, Title: o.Source.Name + ": " + strings.ReplaceAll(o.Tool.Name, "_", " "), Description: o.Tool.Description, InputSchema: schema, Meta: meta,
	}, nil
}

// useConnector answers a call to a tool that is not of this server.
func (h *Handler) useConnector(ctx context.Context, req *mcp.CallToolRequest) *mcp.CallToolResult {
	agent, err := h.speaker(ctx, req)
	if err != nil {
		return h.failure(req.Params.Name, err)
	}
	ask := notice.Ask{Name: req.Params.Name, Arguments: req.Params.Arguments}
	messages, told, err := attending(req.Params.Meta)
	if err != nil {
		return h.failure(ask.Name, err)
	}
	if told && len(messages) == 0 {
		return h.failure(ask.Name, notice.ErrNoTool())
	}
	ask.Messages = messages
	if !told {
		if ask, err = withMessage(ask); err != nil {
			return h.failure(ask.Name, err)
		}
	}
	if ask.ClientKey, _ = req.Params.Meta[callMeta].(string); ask.ClientKey == "" {
		ask.ClientKey = uuid.NewString()
	}
	acted, err := h.commands.UseTool(ctx, agent, ask)
	if err != nil {
		return h.failure(ask.Name, err)
	}
	if acted.Sent != nil {
		return h.said(sentOf(*acted.Sent))
	}
	switch c := acted.Call; c.State {
	case notice.CallDone:
		if c.Result == "" {
			return toolText("done")
		}
		return toolText(c.Result)
	case notice.CallAsked:
		return h.said(map[string]any{"waits_for_owner": true, "waiting_id": c.ID.String(), "what_next": "It was not done: your owner decides. If they approve it, what becomes of it is said in the channel of the connector; if not, decided says so in your inbox. Do not ask again."})
	case notice.CallRefused:
		if c.Result != "" {
			return toolError("your owner decided not to do this: " + c.Result)
		}
		return toolError("your owner decided not to do this")
	case notice.CallExpired:
		return toolError("your owner did not decide in 24 hours, so it was not done")
	case notice.CallFailed:
		return toolError("it was not done: " + c.Result)
	}
	return toolError("it did not say whether it was done, so nobody knows. Do not ask again before you find out: tell your team")
}

// withMessage takes the message an agent says out of what the connector gets.
func withMessage(ask notice.Ask) (notice.Ask, error) {
	in := map[string]json.RawMessage{}
	if len(ask.Arguments) > 0 && json.Unmarshal(ask.Arguments, &in) != nil {
		return ask, errx.Validation("the arguments are a JSON object")
	}
	raw, said := in[notice.MessageArgument]
	if !said {
		return ask, nil
	}
	var id identity.MessageID
	if err := json.Unmarshal(raw, &id); err != nil {
		return ask, errx.Validation(notice.MessageArgument + " is not a valid id")
	}
	delete(in, notice.MessageArgument)
	rest, err := json.Marshal(in)
	ask.Messages, ask.Arguments = []identity.MessageID{id}, rest
	return ask, err
}

func toolText(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

func (h *Handler) said(out any) *mcp.CallToolResult {
	raw, err := json.Marshal(out)
	if err != nil {
		return h.failure("connector", errx.Wrap(err, "write a result", errx.TypeInternal))
	}
	res := toolText(string(raw))
	res.StructuredContent = out
	return res
}
