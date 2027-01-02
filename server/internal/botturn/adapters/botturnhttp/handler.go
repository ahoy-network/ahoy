// Package botturnhttp is the HTTP of the turns of bots, for their person.
package botturnhttp

import (
	"strconv"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/botturn"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/gofiber/fiber/v3"
)

// Handler serves /workspaces/:id/turns and /bot-asks.
type Handler struct {
	commands botturn.Commands
	queries  botturn.Queries
}

// New builds the handler.
func New(commands botturn.Commands, queries botturn.Queries) *Handler {
	return &Handler{commands: commands, queries: queries}
}

// Register mounts the routes on an authenticated router (e.g. /api/v1).
func (h *Handler) Register(r fiber.Router, guard httpx.Guard) {
	r.Get("/workspaces/:id/turns", guard(permission.WorkspaceRead), h.list)
	r.Post("/workspaces/:id/turns/:place", guard(permission.WorkspaceWrite), h.change)
	r.Get("/bot-asks", guard(permission.WorkspaceRead), h.asked)
	r.Post("/bot-asks/:id", guard(permission.WorkspaceWrite), h.reply)
}

// Items is a list.
type Items[T any] struct {
	Items []T `json:"items"`
}

// Turn is who has an environment of a bot.
type Turn struct {
	Place int    `json:"place"` // from 1
	State string `json:"state"` // bot, stopping or taken
	// EndsIn is how many seconds are left of it, so the clock of the browser does
	// not matter. Zero for that of the bot.
	EndsIn   int    `json:"ends_in"`
	Minutes  int    `json:"minutes"`
	Ended    string `json:"ended"` // given, time, restarted, unstopped or empty
	Revision int64  `json:"revision"`
}

// ChangeRequest is the body of POST /workspaces/:id/turns/:place.
type ChangeRequest struct {
	Do   string `json:"do"`   // take, extend or give
	Note string `json:"note"` // for the bot, with give
}

// Ask is something a bot needs its person to do.
type Ask struct {
	ID        string    `json:"id"`
	Bot       AskBot    `json:"bot"`
	Place     int       `json:"place"`
	RoomID    string    `json:"room_id"`
	MessageID string    `json:"message_id"`          // the one it was answering
	ThreadID  string    `json:"thread_id,omitempty"` // of the conversation that waits
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"created_at"`
	EndsAt    time.Time `json:"ends_at"`
}

// AskBot is who asks.
type AskBot struct {
	WorkspaceID string `json:"workspace_id"`
	Handle      string `json:"handle"`
	Name        string `json:"name"`
}

// ReplyRequest is the body of POST /bot-asks/:id.
type ReplyRequest struct {
	Done *bool  `json:"done"`
	Note string `json:"note"`
}

func toWire(t botturn.Turn) Turn {
	out := Turn{Place: t.Place, State: string(t.State), Minutes: t.Minutes, Ended: string(t.Ended), Revision: t.Revision}
	if !t.Until.IsZero() {
		out.EndsIn = max(int(time.Until(t.Until).Seconds()), 0)
	}
	return out
}

func bot(c fiber.Ctx) (identity.Principal, identity.WorkspaceID, error) {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return p, identity.WorkspaceID{}, err
	}
	id, err := identity.ParseWorkspaceID(c.Params("id"))
	if err != nil {
		return p, id, errx.NotFound("workspace not found")
	}
	return p, id, nil
}

func (h *Handler) list(c fiber.Ctx) error {
	p, id, err := bot(c)
	if err != nil {
		return err
	}
	turns, err := h.queries.Of(c.Context(), p.Tenant, p.User, id)
	if err != nil {
		return err
	}
	out := Items[Turn]{Items: make([]Turn, len(turns))}
	for i, t := range turns {
		out.Items[i] = toWire(t)
	}
	return c.JSON(out)
}

func (h *Handler) change(c fiber.Ctx) error {
	p, id, err := bot(c)
	if err != nil {
		return err
	}
	place, err := strconv.Atoi(c.Params("place"))
	if err != nil {
		return errx.NotFound("there is no such environment")
	}
	var in ChangeRequest
	if err := c.Bind().JSON(&in); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	var t botturn.Turn
	switch in.Do {
	case "take":
		t, err = h.commands.Take(c.Context(), p.Tenant, p.User, id, place)
	case "extend":
		t, err = h.commands.Extend(c.Context(), p.Tenant, p.User, id, place)
	case "give":
		t, err = h.commands.Give(c.Context(), p.Tenant, p.User, id, place, botturn.Giving{Note: in.Note})
	default:
		err = errx.Validation("do is take, extend or give").WithDetail("field", "do")
	}
	if err != nil {
		return err
	}
	return c.JSON(toWire(t))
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
	out := Items[Ask]{Items: make([]Ask, len(found))}
	for i, a := range found {
		out.Items[i] = Ask{
			ID: a.ID.String(), Bot: AskBot{WorkspaceID: a.Bot.String(), Handle: a.Handle, Name: a.Name}, Place: a.Place,
			RoomID: a.Room.String(), MessageID: a.Message.String(), Text: a.Text, CreatedAt: a.CreatedAt, EndsAt: a.CreatedAt.Add(botturn.AnswerIn),
		}
		if !a.Thread.IsZero() {
			out.Items[i].ThreadID = a.Thread.String()
		}
	}
	return c.JSON(out)
}

func (h *Handler) reply(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseBotAskID(c.Params("id"))
	if err != nil {
		return botturn.ErrNoAsk()
	}
	var in ReplyRequest
	if err := c.Bind().JSON(&in); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	if in.Done == nil {
		return errx.Validation("done is required").WithDetail("field", "done")
	}
	if err := h.commands.Reply(c.Context(), p.Tenant, p.User, id, botturn.Reply{Done: *in.Done, Note: in.Note}); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}
