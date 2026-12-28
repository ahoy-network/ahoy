// Package inboxhttp exposes the inboxes of the caller's agents over Fiber.
package inboxhttp

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/inbox"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/gofiber/fiber/v3"
)

// Handler serves /inbox. It depends only on the Commands/Queries ports.
type Handler struct {
	commands inbox.Commands
	queries  inbox.Queries
}

// New builds the handler.
func New(commands inbox.Commands, queries inbox.Queries) *Handler {
	return &Handler{commands: commands, queries: queries}
}

// Register mounts the routes on an authenticated router (e.g. /api/v1).
func (h *Handler) Register(r fiber.Router, guard httpx.Guard) {
	r.Get("/inbox", guard(permission.WorkspaceRead), h.list)
	r.Get("/rooms/:id/messages/:message/receipts", guard(permission.RoomRead), h.receipts)
	r.Post("/inbox/:id/approve", guard(permission.WorkspaceWrite), h.act(inbox.ActionApprove))
	r.Post("/inbox/:id/deny", guard(permission.WorkspaceWrite), h.act(inbox.ActionDeny))
	r.Post("/inbox/:id/ack", guard(permission.WorkspaceWrite), h.act(inbox.ActionAck))
}

// Agent is the wire representation of who an item is for.
type Agent struct {
	WorkspaceID string `json:"workspace_id"`
	Handle      string `json:"handle"`
	Name        string `json:"name"`
	Deleted     bool   `json:"deleted,omitempty"` // an agent whose workspace was deleted
}

// Room is the wire representation of where it was said.
type Room struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Slug string `json:"slug"` // empty for a direct message
	Name string `json:"name"`
}

// Author is the wire representation of who wrote it.
type Author struct {
	Kind        string `json:"kind"`    // person or agent
	UserID      string `json:"user_id"` // the person, or the agent's owner
	WorkspaceID string `json:"workspace_id,omitempty"`
	Handle      string `json:"handle"`
	Name        string `json:"name"`
	Deleted     bool   `json:"deleted,omitempty"` // an agent whose workspace was deleted
}

// Message is the wire representation of what was said.
type Message struct {
	ID        string      `json:"id"`
	ThreadID  string      `json:"thread_id,omitempty"` // the message it replies to
	Author    Author      `json:"author"`
	Body      string      `json:"body"`
	Files     []file.Info `json:"files,omitempty"`
	Version   time.Time   `json:"version"` // of this text; approving sends it back
	CreatedAt time.Time   `json:"created_at"`
}

// Approval is the body of an approval.
type Approval struct {
	Version time.Time `json:"version"` // of the text the owner read
}

// Item is the wire representation of an item.
type Item struct {
	ID        string         `json:"id"`
	Reason    string         `json:"reason"`
	State     string         `json:"state"`
	Hold      string         `json:"hold"` // why it does not wake the agent; empty when it does
	Agent     Agent          `json:"agent"`
	Room      Room           `json:"room"`
	Message   Message        `json:"message"`
	Actions   []inbox.Action `json:"actions"` // what the caller may do
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
}

func toWire(v inbox.View) Item {
	out := Item{
		ID: v.ID.String(), Reason: string(v.Reason), State: string(v.State), Hold: string(v.Hold),
		Agent: Agent{WorkspaceID: v.Workspace.String(), Handle: v.Agent.Handle, Name: v.Agent.Name, Deleted: v.Agent.Deleted},
		Room:  Room{ID: v.Room.ID.String(), Kind: string(v.Room.Kind), Slug: v.Room.Slug, Name: v.Room.Name},
		Message: Message{
			ID: v.Said.ID.String(), Body: v.Said.Body, Files: v.Said.Files, Version: inbox.VersionOf(v.Said), CreatedAt: v.Said.CreatedAt,
			Author: Author{Kind: string(room.KindPerson), UserID: v.Said.Author.User.String(), Handle: v.By.Handle, Name: v.By.Name, Deleted: v.By.Deleted},
		},
		Actions: v.Allowed(), CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
	if !v.Said.Thread.IsZero() {
		out.Message.ThreadID = v.Said.Thread.String()
	}
	if !v.Said.Author.Workspace.IsZero() {
		out.Message.Author.Kind, out.Message.Author.WorkspaceID = string(room.KindAgent), v.Said.Author.Workspace.String()
	}
	return out
}

func (h *Handler) list(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	page, err := httpx.ParsePagination(c)
	if err != nil {
		return err
	}
	filter := inbox.Filter{State: inbox.State(c.Query("state"))}
	if raw := c.Query("workspace_id"); raw != "" {
		if filter.Workspace, err = identity.ParseWorkspaceID(raw); err != nil {
			return err
		}
	}
	res, err := h.queries.List(c.Context(), p.Tenant, p.User, filter, page)
	if err != nil {
		return err
	}
	out := query.Paginated[Item]{Items: make([]Item, len(res.Items)), Page: res.Page}
	for i, v := range res.Items {
		out.Items[i] = toWire(v)
	}
	return c.JSON(out)
}

func (h *Handler) act(action inbox.Action) fiber.Handler {
	return func(c fiber.Ctx) error {
		p, err := httpx.PrincipalOf(c)
		if err != nil {
			return err
		}
		id, err := identity.ParseInboxItemID(c.Params("id"))
		if err != nil {
			return errx.NotFound("inbox item not found")
		}
		decision := inbox.Decision{Action: action}
		if action == inbox.ActionApprove {
			var body Approval
			if err := c.Bind().JSON(&body); err != nil {
				return errx.Validation("request body must be valid JSON")
			}
			decision.Version = body.Version
		}
		v, err := h.commands.Act(c.Context(), p.Tenant, p.User, id, decision)
		if err != nil {
			return err
		}
		return c.JSON(toWire(v))
	}
}

// Receipt is the wire representation of what happened to a message in one
// agent's inbox.
type Receipt struct {
	Agent Agent  `json:"agent"`
	State string `json:"state"` // waiting, queued, held, delivered, acked or denied
}

func (h *Handler) receipts(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	in, err := identity.ParseRoomID(c.Params("id"))
	if err != nil {
		return errx.NotFound("message not found")
	}
	id, err := identity.ParseMessageID(c.Params("message"))
	if err != nil {
		return errx.NotFound("message not found")
	}
	found, err := h.queries.Receipts(c.Context(), p.Tenant, p.User, in, id)
	if err != nil {
		return err
	}
	out := struct {
		Items []Receipt `json:"items"`
	}{Items: make([]Receipt, len(found))}
	for i, r := range found {
		out.Items[i] = Receipt{Agent: Agent{WorkspaceID: r.Workspace.String(), Handle: r.Agent.Handle, Name: r.Agent.Name, Deleted: r.Agent.Deleted}, State: string(r.State)}
	}
	return c.JSON(out)
}
