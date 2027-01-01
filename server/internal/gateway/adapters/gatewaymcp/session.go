package gatewaymcp

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/gateway"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	// connectionKey is where the connection travels in the token's extras.
	connectionKey = "ahoy.connection"
	// sessionHeader is the id the ahoy program gives the chat it runs in. It
	// outlives the MCP session, which a restart of this server ends.
	sessionHeader = "Ahoy-Session"
	// mcpSessionHeader is the protocol's own.
	mcpSessionHeader = "Mcp-Session-Id"
)

// tokenOf is what a request carries once its credential is checked. The MCP
// session belongs to that very credential.
func tokenOf(credential string, c gateway.Connection) *auth.TokenInfo {
	return &auth.TokenInfo{UserID: credential, Extra: map[string]any{connectionKey: c}}
}

// connectionOf returns the session a request is made from. Without an id of its
// own it is the MCP session.
func connectionOf(info *auth.TokenInfo, mcpSession string) (gateway.Connection, error) {
	if info == nil {
		return gateway.Connection{}, fmt.Errorf("%w", auth.ErrInvalidToken)
	}
	c, ok := info.Extra[connectionKey].(gateway.Connection)
	if !ok {
		return gateway.Connection{}, fmt.Errorf("%w", auth.ErrInvalidToken)
	}
	if c.Session.IsZero() {
		id, err := identity.ParseAgentSessionID(mcpSession)
		if err != nil {
			return gateway.Connection{}, errors.New("the session has no id")
		}
		c.Session = id
	}
	return c, nil
}

// connection returns the session a message comes from, with the name its client
// gave itself.
func connection(req mcp.Request) (gateway.Connection, error) {
	var info *auth.TokenInfo
	if extra := req.GetExtra(); extra != nil {
		info = extra.TokenInfo
	}
	session, ok := req.GetSession().(*mcp.ServerSession)
	if !ok || session == nil {
		return gateway.Connection{}, errors.New("the message belongs to no session")
	}
	c, err := connectionOf(info, session.ID())
	if err != nil {
		return c, err
	}
	params, _ := req.GetParams().(*mcp.InitializeParams)
	if params == nil {
		params = session.InitializeParams()
	}
	if params != nil && params.ClientInfo != nil {
		c.Tool = label(params.ClientInfo.Name)
	}
	return c, nil
}

// lifecycle attaches a session opened with a key before it starts, and takes a
// ping as the sign of life of a session with nothing to say.
func (h *Handler) lifecycle(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		switch method {
		case "initialize":
			c, err := connection(req)
			if err != nil {
				return nil, err
			}
			if err := h.commands.Open(ctx, c); err != nil {
				return nil, errors.New(h.describe(method, err))
			}
		case "ping":
			if pluginOf(req) != "" { // it does not say of which chat
				break
			}
			c, err := connection(req)
			if err != nil {
				return nil, err
			}
			if _, _, err := h.commands.Speaker(ctx, c); err != nil {
				return nil, errors.New(h.describe(method, err))
			}
		}
		if call, ok := req.(*mcp.CallToolRequest); ok && !h.own[call.Params.Name] {
			return h.useConnector(ctx, call), nil
		}
		res, err := next(ctx, method, req)
		if err == nil && method == "tools/list" {
			res = h.withConnectors(ctx, req, withoutPlugin(req, res))
		}
		return res, err
	}
}

// detachOnDelete takes out of its workspace a session whose client says it
// ended, also when this server no longer knows its MCP session. The one of an
// app outlives each of its chats, and the chat of a plugin its MCP sessions.
func (h *Handler) detachOnDelete(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			c, err := connectionOf(auth.TokenInfoFromContext(r.Context()), r.Header.Get(mcpSessionHeader))
			if err == nil && !c.IsApp() {
				err = h.commands.Close(r.Context(), c)
			}
			if err != nil {
				h.log.Warn("session not detached", "err", err)
			}
		}
		next.ServeHTTP(w, r)
	})
}

// speaker returns the agent a tool is called by, or what to tell a session that
// is in no workspace.
func (h *Handler) speaker(ctx context.Context, req *mcp.CallToolRequest) (gateway.Agent, error) {
	c, err := h.caller(ctx, req)
	if err != nil {
		return gateway.Agent{}, err
	}
	agent, ok, err := h.commands.Speaker(ctx, c)
	if err != nil {
		return gateway.Agent{}, err
	}
	if !ok {
		return gateway.Agent{}, errx.Business(noWorkspaceText)
	}
	agent.At, err = spotOf(req.Params.Meta)
	return agent, err
}
