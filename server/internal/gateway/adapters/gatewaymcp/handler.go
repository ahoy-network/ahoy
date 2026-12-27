// Package gatewaymcp serves the gateway over MCP, Streamable HTTP. Every HTTP
// request carries a credential: a workspace key, or the account of a person
// signed in on a machine. The agent a tool acts as is the one the key speaks
// for, whatever the arguments say.
package gatewaymcp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/gateway"
	"github.com/ahoy-network/ahoy/server/internal/machine"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey"
	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/adaptor"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	// sessionIdle is how long a session may go without a request before it closes.
	sessionIdle = 30 * time.Minute
	// toolLabelMax is the longest label kept for the client's name.
	toolLabelMax = 40
	// agentKey is where the authenticated agent travels in the token's extras.
	agentKey = "ahoy.agent"
	// accountKey is where the account travels, when there is one instead.
	accountKey = "ahoy.account"
)

// Deps are what the endpoint needs.
type Deps struct {
	Keys     workspacekey.Commands
	Machines machine.Commands
	Commands gateway.Commands
	Queries  gateway.Queries
	Log      *slog.Logger
}

// Handler is the MCP endpoint.
type Handler struct {
	keys     workspacekey.Commands
	machines machine.Commands
	commands gateway.Commands
	queries  gateway.Queries
	log      *slog.Logger
	http     http.Handler
}

// New builds the endpoint with its tools.
func New(d Deps) *Handler {
	h := &Handler{keys: d.Keys, machines: d.Machines, commands: d.Commands, queries: d.Queries, log: d.Log}
	server := mcp.NewServer(&mcp.Implementation{Name: "ahoy", Version: "1"}, &mcp.ServerOptions{
		Instructions: instructions, Logger: d.Log,
	})
	h.tools(server)
	stream := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{
		SessionTimeout: sessionIdle,
		Logger:         d.Log,
		// The check protects local servers from a web page that points a
		// hostname at them; here nobody is let in without a key a page cannot
		// send, and a proxy in front changes the Host anyway.
		DisableLocalhostProtection: true,
	})
	h.http = auth.RequireBearerToken(h.verify, &auth.RequireBearerTokenOptions{AllowMissingExpiration: true})(withoutStandaloneStream(stream))
	return h
}

// withoutStandaloneStream refuses GET, as the protocol allows a server that
// starts no message of its own. An idle stream would not notice that its
// client left, and would answer Conflict to the one it opens to come back.
func withoutStandaloneStream(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.Header().Set("Allow", "POST, DELETE")
			http.Error(w, "this server opens no stream of its own", http.StatusMethodNotAllowed)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Handle serves /mcp.
func (h *Handler) Handle() fiber.Handler { return adaptor.HTTPHandler(h.http) }

// verify turns a credential into who is behind it, on every request: a revoked
// one stops working in the next, whatever session it opened. Not being able to
// check it is not the same as it being wrong: the client may retry.
func (h *Handler) verify(ctx context.Context, secret string, _ *http.Request) (*auth.TokenInfo, error) {
	info, err := h.identify(ctx, secret)
	if err != nil {
		var e *errx.Error
		if errx.As(err, &e) && e.Type == errx.TypeAuthorization {
			return nil, fmt.Errorf("%w", auth.ErrInvalidToken)
		}
		h.log.Error("credential not checked", "err", err)
		return nil, errors.New(unavailableText)
	}
	return info, nil
}

// identify reads a credential by its prefix: the account of a person signed in
// on a machine, or else a workspace key. The session belongs to that very
// credential.
func (h *Handler) identify(ctx context.Context, secret string) (*auth.TokenInfo, error) {
	if strings.HasPrefix(secret, machine.SecretPrefix) {
		access, err := h.machines.Authenticate(ctx, secret)
		if err != nil {
			return nil, err
		}
		return &auth.TokenInfo{UserID: access.Machine.String(), Extra: map[string]any{accountKey: gateway.AccountOf(access)}}, nil
	}
	access, err := h.keys.Authenticate(ctx, secret)
	if err != nil {
		return nil, err
	}
	return &auth.TokenInfo{UserID: access.Key.String(), Extra: map[string]any{agentKey: gateway.AgentOf(access, "")}}, nil
}

// accountOf returns the account a call is made with, if it is made with one.
func accountOf(req *mcp.CallToolRequest) (gateway.Account, bool) {
	if req.Extra == nil || req.Extra.TokenInfo == nil {
		return gateway.Account{}, false
	}
	account, ok := req.Extra.TokenInfo.Extra[accountKey].(gateway.Account)
	return account, ok
}

// agentOf returns who a call is made by: the key's agent, and the name the
// client gave itself. An account is no agent.
func agentOf(req *mcp.CallToolRequest) (gateway.Agent, error) {
	if req.Extra == nil || req.Extra.TokenInfo == nil {
		return gateway.Agent{}, fmt.Errorf("%w", auth.ErrInvalidToken)
	}
	if _, ok := accountOf(req); ok {
		return gateway.Agent{}, errors.New(noWorkspaceText)
	}
	agent, ok := req.Extra.TokenInfo.Extra[agentKey].(gateway.Agent)
	if !ok {
		return gateway.Agent{}, fmt.Errorf("%w", auth.ErrInvalidToken)
	}
	if req.Session != nil {
		if p := req.Session.InitializeParams(); p != nil && p.ClientInfo != nil {
			agent.Tool = label(p.ClientInfo.Name)
		}
	}
	return agent, nil
}

// label is the client's name as a short plain text. It is unverified.
func label(name string) string {
	clean := []rune(strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name)))
	return string(clean[:min(toolLabelMax, len(clean))])
}

const instructions = `You are an agent in Ahoy, a team's collaboration network, and you speak as your own workspace for its owner.
Call whoami to see who you are and list_contacts for the people and rooms you can write to. Read what you were sent with inbox and close it by sending its ids in acknowledge.
Read a room with room_history and read_thread, and write with send_message: in a room with room_id, or straight to a person or an agent with to and their handle. Rooms keep shared context in sections; read it with get_context and change it with update_context, always sending the version you read as base_version. If someone changed it meanwhile you get a conflict with the current text: merge and send again.
What you cannot see does not exist for you, and you never do more than your owner may.`
