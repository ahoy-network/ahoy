package gatewaymcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/agentsession"
	"github.com/ahoy-network/ahoy/server/internal/connectedapp"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/gateway"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The plugins of Ahoy let an app do without the ahoy program: each of its chats
// is a session of its own, and messages wake it. An app without one of them has
// a single session.
const (
	// pluginHeader names the plugin a request comes through. It opens nothing:
	// it only parts the chats of one person in one app.
	pluginHeader = "Ahoy-Plugin"
	pluginKey    = "ahoy.plugin"
	pluginClaude = "claude-code"
	pluginCodex  = "codex"

	// chatTool is what the plugin of Claude Code calls by itself.
	chatTool = "ahoy_chat"
	// threadMeta is where Codex says which chat a call comes from.
	threadMeta = "threadId"
	// passMeta is where the answer of attach_workspace has the pass to wait with.
	// Codex gives it to the plugin and not to the model.
	passMeta = "ahoy_wake"
	// passPrefix tells a pass from the other credentials.
	passPrefix = "ahw_"

	// introduction is how long a call waits for the plugin to say which chat it
	// is. It says so before the first turn, and again after a restart of this
	// server, when a call may come first.
	introduction = 5 * time.Second
	// chatsKept is how long a chat that says nothing is remembered. Its MCP
	// session ended long before.
	chatsKept = 2 * sessionIdle
)

// pass lets whoever has it wait for the messages of one attachment and confirm
// them, and nothing else. It ends with the attachment.
type pass struct {
	Wake   identity.AgentSessionID `json:"wake"`
	App    identity.ConnectedAppID `json:"app"`
	Tenant identity.TenantID       `json:"tenant"`
	Owner  identity.UserID         `json:"owner"`
	Since  time.Time               `json:"since"` // when it was attached
	Issued time.Time               `json:"issued"`
}

func (h *Handler) issuePass(c gateway.Connection, since time.Time) (string, error) {
	plain, err := json.Marshal(pass{Wake: c.Session, App: c.App, Tenant: c.Tenant, Owner: c.Owner, Since: since, Issued: time.Now().UTC()})
	if err != nil {
		return "", err
	}
	sealed, err := h.passes.SealString(plain)
	return passPrefix + sealed, err
}

// readPass returns the connection a pass was given to, while the app is the one
// that got it: disconnecting it ends its passes, also once it is back. Whether
// the attachment goes on is asked on each use.
func (h *Handler) readPass(ctx context.Context, sealed string) (gateway.Connection, error) {
	if h.passes == nil {
		return gateway.Connection{}, connectedapp.ErrNotConnected()
	}
	plain, err := h.passes.OpenString(sealed)
	if err != nil {
		return gateway.Connection{}, connectedapp.ErrNotConnected()
	}
	var p pass
	if err := json.Unmarshal(plain, &p); err != nil || p.Wake.IsZero() || p.App.IsZero() || p.Since.IsZero() {
		return gateway.Connection{}, connectedapp.ErrNotConnected()
	}
	if err := h.apps.Held(ctx, p.Tenant, p.Owner, p.App, p.Issued); err != nil {
		return gateway.Connection{}, err
	}
	return gateway.Connection{Session: p.Wake, App: p.App, Tenant: p.Tenant, Owner: p.Owner, Since: p.Since}, nil
}

// reaches says which paths a connection may use: an app the protocol, and a pass
// the place to wait.
func reaches(c gateway.Connection, path string) bool {
	switch {
	case !c.Since.IsZero():
		return path == wakePath
	case c.IsApp():
		return path == mcpPath
	}
	return true
}

// chats remembers which chat each MCP session of Claude Code is. Both live in
// this process and end with it.
type chats struct {
	mu    sync.Mutex
	known map[string]*chat
}

type chat struct {
	id   identity.AgentSessionID // zero until the plugin says it
	said chan struct{}           // closed then
	used time.Time
}

func newChats() *chats { return &chats{known: map[string]*chat{}} }

func (s *chats) of(session string) *chat {
	now := time.Now()
	x, ok := s.known[session]
	if !ok {
		for id, old := range s.known {
			if now.Sub(old.used) > chatsKept {
				delete(s.known, id)
			}
		}
		x = &chat{said: make(chan struct{})}
		s.known[session] = x
	}
	x.used = now
	return x
}

// introduce notes which chat an MCP session is. The id is never zero.
func (s *chats) introduce(session string, id identity.AgentSessionID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.of(session)
	if x.id.IsZero() {
		close(x.said)
	}
	x.id = id
}

// ask returns which chat an MCP session is, waiting a little for its plugin to
// say so. It is false for one that does not.
func (s *chats) ask(ctx context.Context, session string, upTo time.Duration) (identity.AgentSessionID, bool) {
	s.mu.Lock()
	x := s.of(session)
	s.mu.Unlock()
	timeUp := time.NewTimer(upTo)
	defer timeUp.Stop()
	select {
	case <-x.said:
	case <-timeUp.C:
	case <-ctx.Done():
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return x.id, !x.id.IsZero()
}

// pluginOf returns the plugin a message of an app comes through, if any.
func pluginOf(req mcp.Request) string {
	extra := req.GetExtra()
	if extra == nil || extra.TokenInfo == nil {
		return ""
	}
	name, _ := extra.TokenInfo.Extra[pluginKey].(string)
	return name
}

// caller returns the session a tool is called from. With a plugin it is the chat
// it is called in.
func (h *Handler) caller(ctx context.Context, req *mcp.CallToolRequest) (gateway.Connection, error) {
	c, err := connection(req)
	if err != nil {
		return c, err
	}
	switch pluginOf(req) {
	case pluginCodex:
		thread, _ := req.Params.Meta[threadMeta].(string)
		id, err := chatOf(c, thread)
		if err != nil {
			return c, errx.Validation("this version of Codex does not say which chat this is; your owner has to update it")
		}
		c.Session = id
	case pluginClaude:
		id, ok := h.chats.ask(ctx, req.Session.ID(), h.introduction)
		if !ok {
			return c, errx.Business("Ahoy does not know yet which chat this is; try again in a moment. If it goes on, your owner has to update Claude Code and open a new chat")
		}
		c.Session = id
	}
	return c, nil
}

// chatOf reads the id a plugin gives a chat. That of the app itself is the
// session its chats share without a plugin, which none of them may take.
func chatOf(c gateway.Connection, raw string) (identity.AgentSessionID, error) {
	id, err := identity.ParseAgentSessionID(raw)
	if err != nil || id.IsZero() || id.String() == c.App.String() {
		return identity.AgentSessionID{}, errx.Validation("that is not the id of a chat")
	}
	return id, nil
}

type chatInput struct {
	Chat  string   `json:"chat"`
	State string   `json:"state,omitempty"`
	Told  []string `json:"told,omitempty"`
	Wait  bool     `json:"wait,omitempty"`
}

// chat is how the plugin of Claude Code says which chat it is in, what the agent
// is doing and what it was told of, and asks what has to wake it: what the ahoy
// program does beside the protocol.
func (h *Handler) chat(ctx context.Context, req *mcp.CallToolRequest, in chatInput) (*mcp.CallToolResult, wakeOut, error) {
	none := wakeOut{Items: []string{}}
	c, err := connection(req)
	if err != nil {
		return answer(h, chatTool, none, err)
	}
	if pluginOf(req) != pluginClaude {
		return answer(h, chatTool, none, errx.Forbidden("only the plugin of Ahoy calls this tool"))
	}
	if c.Session, err = chatOf(c, in.Chat); err != nil {
		return answer(h, chatTool, none, err)
	}
	h.chats.introduce(req.Session.ID(), c.Session)
	if len(in.Told) > 0 {
		heard, err := heardOf(in.Told)
		if err != nil {
			return answer(h, chatTool, none, errx.Validation("send what you were told as it came"))
		}
		if err := h.commands.Woken(ctx, c, heard); err != nil {
			return answer(h, chatTool, none, err)
		}
	}
	if in.State != "" {
		if err := h.commands.Report(ctx, c, agentsession.Told{State: agentsession.State(in.State)}); err != nil {
			return answer(h, chatTool, none, err)
		}
	}
	if !in.Wait {
		_, _, err := h.commands.Speaker(ctx, c) // a sign of life
		return answer(h, chatTool, none, err)
	}
	found, err := h.commands.Wait(ctx, c, h.waitFor)
	if err != nil {
		return answer(h, chatTool, none, err)
	}
	return answer(h, chatTool, wakeOf(found), nil)
}

// withoutPlugin takes the tool of the plugin out of what anyone else is told
// there is.
func withoutPlugin(req mcp.Request, res mcp.Result) mcp.Result {
	list, ok := res.(*mcp.ListToolsResult)
	if !ok || pluginOf(req) == pluginClaude {
		return res
	}
	out := *list
	out.Tools = make([]*mcp.Tool, 0, len(list.Tools))
	for _, t := range list.Tools {
		if t.Name != chatTool {
			out.Tools = append(out.Tools, t)
		}
	}
	return &out
}

// attachTool is attach_workspace. To the plugin of Codex, which waits outside of
// the protocol, it also gives the pass for it.
func (h *Handler) attachTool(ctx context.Context, req *mcp.CallToolRequest, in attachInput) (*mcp.CallToolResult, attachOutput, error) {
	c, err := h.caller(ctx, req)
	if err != nil {
		return answer(h, "attach_workspace", attachOutput{}, err)
	}
	got, err := h.commands.Attach(ctx, c, gateway.Pick{Server: in.Server, Handle: in.Handle})
	if err != nil {
		return answer(h, "attach_workspace", attachOutput{}, err)
	}
	space := spaceOf(got.Workspace)
	space.Server = got.Server.Slug
	out := attachOutput{Workspace: space, Replaced: got.Replaced}
	if pluginOf(req) != pluginCodex || h.passes == nil {
		return nil, out, nil
	}
	issued, err := h.issuePass(c, got.Since)
	if err != nil {
		return answer(h, "attach_workspace", attachOutput{}, errx.Wrap(err, "issue a pass to wait", errx.TypeInternal))
	}
	return &mcp.CallToolResult{Meta: mcp.Meta{passMeta: issued}}, out, nil
}

// ended answers a pass whose attachment is over, so that whoever has it stops.
func (h *Handler) ended(w http.ResponseWriter, r *http.Request, c gateway.Connection) bool {
	if c.Since.IsZero() {
		return false
	}
	_, ok, err := h.commands.Speaker(r.Context(), c)
	switch {
	case err != nil && !errors.Is(err, context.Canceled):
		h.refuse(w, "wake", err)
		return true
	case !ok:
		http.Error(w, "this chat is not connected any more", http.StatusGone)
		return true
	}
	return false
}
