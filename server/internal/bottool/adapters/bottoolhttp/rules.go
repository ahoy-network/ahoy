package bottoolhttp

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/gofiber/fiber/v3"
)

// Action is something a tool can do, as the bot found it.
type Action struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	Kind  string `json:"kind"` // read, change or delete
}

// RulesRequest is the body of PUT /workspaces/:id/tools/:tool/rules. What is not
// named stays as it was.
type RulesRequest struct {
	Mode       string                     `json:"mode"`       // ask, read or free
	Exceptions map[string]*bottool.Permit `json:"exceptions"` // free, ask or never, by action; null takes one away
}

// SignInRequest is the body of POST /workspaces/:id/tools/:tool/sign-in, which
// may be left out.
type SignInRequest struct {
	Mode string `json:"mode"`
}

// AskedCall is something a bot wants to do with a tool.
type AskedCall struct {
	ID     string `json:"id"`
	Tool   string `json:"tool"` // its title
	Action string `json:"action"`
	Kind   string `json:"kind"`
	// Arguments are exactly what is done if it is approved.
	Arguments []bottool.Argument `json:"arguments"`
	Bot       CallBot            `json:"bot"`
	RoomID    string             `json:"room_id"`
	MessageID string             `json:"message_id"` // the one it was answering
	Always    bool               `json:"always"`     // it may be said not to ask again
	CreatedAt time.Time          `json:"created_at"`
	EndsAt    time.Time          `json:"ends_at"`
}

// CallBot is who asks.
type CallBot struct {
	WorkspaceID string `json:"workspace_id"`
	Handle      string `json:"handle"`
	Name        string `json:"name"`
}

// DecisionRequest is the body of POST /tool-calls/:id.
type DecisionRequest struct {
	Approve *bool  `json:"approve"`
	Reason  string `json:"reason"`
	Always  bool   `json:"always"`
}

func (h *Handler) rule(c fiber.Ctx) error {
	p, ws, err := bot(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseBotToolID(c.Params("tool"))
	if err != nil {
		return bottool.NotFound()
	}
	var in RulesRequest
	if err := body(c, &in); err != nil {
		return err
	}
	v, err := h.commands.Rule(c.Context(), p.Tenant, p.User, ws, id, bottool.Ruling{Mode: bottool.Mode(in.Mode), Exceptions: in.Exceptions})
	if err != nil {
		return err
	}
	return c.JSON(choice(v))
}

func (h *Handler) asked(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	found, err := h.queries.Asked(c.Context(), p.Tenant, p.User)
	if err != nil {
		return err
	}
	out := Items[AskedCall]{Items: make([]AskedCall, len(found))}
	for i, v := range found {
		out.Items[i] = AskedCall{
			ID: v.ID.String(), Tool: v.Title, Action: v.Action, Kind: string(v.Kind), Arguments: v.Given(),
			Bot:    CallBot{WorkspaceID: v.Bot.String(), Handle: v.Handle, Name: v.Name},
			RoomID: v.Room.String(), MessageID: v.Message.String(), Always: v.Always, CreatedAt: v.CreatedAt, EndsAt: v.CreatedAt.Add(bottool.DecideIn),
		}
	}
	return c.JSON(out)
}

func (h *Handler) decide(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseBotToolCallID(c.Params("id"))
	if err != nil {
		return bottool.ErrNoCall()
	}
	var in DecisionRequest
	if err := body(c, &in); err != nil {
		return err
	}
	if in.Approve == nil {
		return errx.Validation("approve is required").WithDetail("field", "approve")
	}
	if err := h.commands.Decide(c.Context(), p.Tenant, p.User, id, bottool.Decision{Approve: *in.Approve, Reason: in.Reason, Always: in.Always}); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}
