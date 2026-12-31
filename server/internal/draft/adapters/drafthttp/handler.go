// Package drafthttp exposes the drafts of the caller over Fiber.
package drafthttp

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/draft"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/gofiber/fiber/v3"
)

// Handler serves /drafts. It depends only on the Commands/Queries ports.
type Handler struct {
	commands draft.Commands
	queries  draft.Queries
}

// New builds the handler.
func New(commands draft.Commands, queries draft.Queries) *Handler {
	return &Handler{commands: commands, queries: queries}
}

// Register mounts the routes on an authenticated router (e.g. /api/v1).
func (h *Handler) Register(r fiber.Router, guard httpx.Guard) {
	r.Get("/drafts", guard(permission.RoomRead), h.list)
	r.Post("/rooms/:id/messages/:message/draft", guard(permission.MessageSend), h.ask)
	r.Post("/drafts/:id/send", guard(permission.MessageSend), h.send)
	r.Get("/drafts/:id/files/:file", guard(permission.RoomRead), h.file)
	r.Delete("/drafts/:id", guard(permission.MessageSend), h.drop)
	r.Post("/drafts/:id/decline", guard(permission.MessageSend), h.drop)
}

// Agent is the wire representation of who writes a draft.
type Agent struct {
	WorkspaceID string `json:"workspace_id"`
	Handle      string `json:"handle"`
	Name        string `json:"name"`
}

// Room is the wire representation of where it goes.
type Room struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Slug    string `json:"slug"` // empty for a direct message
	Name    string `json:"name"`
	Between string `json:"between,omitempty"` // of a direct message: people, agents, or mixed
}

// Author is the wire representation of who wrote what it answers, or gets it.
type Author struct {
	Kind        string `json:"kind"`    // person or agent
	UserID      string `json:"user_id"` // the person, or the agent's owner
	WorkspaceID string `json:"workspace_id,omitempty"`
	Handle      string `json:"handle"`
	Name        string `json:"name"`
	Deleted     bool   `json:"deleted,omitempty"`
}

// Message is the wire representation of what it answers.
type Message struct {
	ID        string      `json:"id"`
	Author    Author      `json:"author"`
	Body      string      `json:"body"`
	Files     []file.Info `json:"files,omitempty"`
	CreatedAt time.Time   `json:"created_at"`
}

// Draft is the wire representation of an open draft.
type Draft struct {
	ID        string      `json:"id"`
	Origin    string      `json:"origin"` // asked by the caller, review of an answer of their agent, or file it wants to send
	State     string      `json:"state"`  // asked, ready or sending
	Body      string      `json:"body"`   // empty while it is asked
	Files     []file.Info `json:"files,omitempty"`
	Agent     Agent       `json:"agent"`
	Room      Room        `json:"room"`
	ThreadID  string      `json:"thread_id,omitempty"` // where it goes
	Message   *Message    `json:"message,omitempty"`   // missing when it answers nothing
	To        []Author    `json:"to,omitempty"`        // of files for a direct message: the others who will have them
	ToOutside bool        `json:"to_outside,omitempty"`
	Outside   string      `json:"outside,omitempty"` // who is outside in the thread it goes to
	CreatedAt time.Time   `json:"created_at"`
	UpdatedAt time.Time   `json:"updated_at"`
}

func toWire(v draft.View) Draft {
	out := Draft{
		ID: v.ID.String(), Origin: string(v.Origin), State: string(v.State), Body: v.Body, Files: v.Files,
		Agent:     Agent{WorkspaceID: v.Workspace.String(), Handle: v.Agent.Handle, Name: v.Agent.Name},
		Room:      Room{ID: v.Room.ID.String(), Kind: string(v.Room.Kind), Slug: v.Room.Slug, Name: v.Room.Name, Between: string(v.Room.Between())},
		ToOutside: v.ToOutside, Outside: v.Said.Outside,
		CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
	if !v.Thread.IsZero() {
		out.ThreadID = v.Thread.String()
	}
	if !v.Said.ID.IsZero() {
		out.Message = &Message{ID: v.Said.ID.String(), Body: v.Said.Body, Files: v.Said.Files, CreatedAt: v.Said.CreatedAt, Author: authorOf(v.Said.Author.Participant, v.By)}
		out.Message.Author.Kind, out.Message.Author.UserID = v.Said.AuthorKind(), v.Said.Writer()
	}
	for _, p := range v.To {
		out.To = append(out.To, authorOf(p.Participant(), p.Named))
	}
	return out
}

func authorOf(p room.Participant, n room.Named) Author {
	out := Author{Kind: string(room.KindPerson), UserID: p.User.String(), Handle: n.Handle, Name: n.Name, Deleted: n.Deleted}
	if !p.Workspace.IsZero() {
		out.Kind, out.WorkspaceID = string(room.KindAgent), p.Workspace.String()
	}
	return out
}

func (h *Handler) file(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseDraftID(c.Params("id"))
	if err != nil {
		return errx.NotFound("draft not found")
	}
	wanted, err := identity.ParseFileID(c.Params("file"))
	if err != nil {
		return file.NotFound()
	}
	f, content, err := h.queries.File(c.Context(), p.Tenant, p.User, id, wanted)
	if err != nil {
		return err
	}
	return httpx.SendFile(c, httpx.File{Name: f.Name, Type: f.Type, Size: f.Size, Content: content})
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
	res, err := h.queries.List(c.Context(), p.Tenant, p.User, page)
	if err != nil {
		return err
	}
	out := query.Paginated[Draft]{Items: make([]Draft, len(res.Items)), Page: res.Page}
	for i, v := range res.Items {
		out.Items[i] = toWire(v)
	}
	return c.JSON(out)
}

// AskRequest is the body of POST /rooms/:id/messages/:message/draft.
type AskRequest struct {
	WorkspaceID identity.WorkspaceID `json:"workspace_id"` // one of the caller's agents
}

func (h *Handler) ask(c fiber.Ctx) error {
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
	var body AskRequest
	if err := c.Bind().JSON(&body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	v, err := h.commands.Ask(c.Context(), p.Tenant, p.User, in, id, draft.Ask{Workspace: body.WorkspaceID})
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(toWire(v))
}

// SendRequest is the body of POST /drafts/:id/send.
type SendRequest struct {
	Body    string `json:"body"`    // the text the caller read, or rewrote
	Outside bool   `json:"outside"` // of one the caller asked for: send it outside too
}

// Sent is the answer to it.
type Sent struct {
	RoomID    string `json:"room_id"`
	MessageID string `json:"message_id"`
}

func (h *Handler) send(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseDraftID(c.Params("id"))
	if err != nil {
		return errx.NotFound("draft not found")
	}
	var body SendRequest
	if err := c.Bind().JSON(&body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	d, err := h.commands.Send(c.Context(), p.Tenant, p.User, id, draft.Send(body))
	if err != nil {
		return err
	}
	return c.JSON(Sent{RoomID: d.Room.String(), MessageID: d.Sent.String()})
}

// DeclineRequest is the body of POST /drafts/:id/decline.
type DeclineRequest struct {
	Reason string `json:"reason"` // the agent reads it
}

func (h *Handler) drop(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseDraftID(c.Params("id"))
	if err != nil {
		return errx.NotFound("draft not found")
	}
	var body DeclineRequest
	if len(c.Body()) > 0 {
		if err := c.Bind().JSON(&body); err != nil {
			return errx.Validation("request body must be valid JSON")
		}
	}
	if err := h.commands.Drop(c.Context(), p.Tenant, p.User, id, draft.Decline(body)); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}
