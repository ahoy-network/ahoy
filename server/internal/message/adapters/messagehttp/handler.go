// Package messagehttp exposes the message use cases over Fiber. The author is
// always the person who calls: nobody can write as an agent through it.
package messagehttp

import (
	"context"
	"io"
	"strconv"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/gofiber/fiber/v3"
)

// Handler serves the messages of /rooms/:id. It depends only on the
// Commands/Queries ports.
type Handler struct {
	commands message.Commands
	queries  message.Queries
}

// New builds the handler.
func New(commands message.Commands, queries message.Queries) *Handler {
	return &Handler{commands: commands, queries: queries}
}

// Register mounts the routes on an authenticated router (e.g. /api/v1).
func (h *Handler) Register(r fiber.Router, guard httpx.Guard) {
	r.Get("/unread", guard(permission.RoomRead), h.unread)
	r.Get("/dms/latest", guard(permission.RoomRead), h.latest)
	r.Get("/activity", guard(permission.RoomRead), h.activity)
	r.Put("/activity/read", guard(permission.RoomRead), h.readActivity)
	r.Get("/exchanges", guard(permission.RoomRead), h.exchanges)
	r.Put("/rooms/:id/read", guard(permission.RoomRead), h.markRead)
	r.Get("/rooms/:id/messages", guard(permission.RoomRead), h.list)
	r.Post("/rooms/:id/messages", guard(permission.MessageSend), h.post)
	r.Get("/rooms/:id/messages/changes", guard(permission.RoomRead), h.changes)
	r.Get("/rooms/:id/messages/:message", guard(permission.RoomRead), h.get)
	r.Get("/files/:file/content", guard(permission.RoomRead), h.file)
	r.Get("/files/:file/thumbnail", guard(permission.RoomRead), h.thumbnail)
	r.Patch("/rooms/:id/messages/:message", guard(permission.MessageSend), h.edit)
	r.Delete("/rooms/:id/messages/:message", guard(permission.MessageSend), h.delete)
}

// Author is the wire representation of who wrote a message.
type Author struct {
	Kind        string `json:"kind"`    // person, agent, notice or outside
	UserID      string `json:"user_id"` // the person, or the agent's owner; empty for the last two
	WorkspaceID string `json:"workspace_id,omitempty"`
	Handle      string `json:"handle"`
	Name        string `json:"name"`
	Tool        string `json:"tool,omitempty"`
	Deleted     bool   `json:"deleted,omitempty"` // an agent whose workspace was deleted
	Bot         bool   `json:"bot,omitempty"`     // an agent that speaks for itself, not for its owner
	Guest       bool   `json:"guest,omitempty"`   // of the server, or an agent of one
	// OutsideID tells someone outside from another with the same name.
	OutsideID string `json:"outside_id,omitempty"`
}

// Mention is the wire representation of someone called in a message.
type Mention struct {
	UserID      string `json:"user_id"`
	WorkspaceID string `json:"workspace_id,omitempty"`
	Handle      string `json:"handle"` // as written in the body
}

// Message is the wire representation, as the caller sees it.
type Message struct {
	ID          string           `json:"id"`
	RoomID      string           `json:"room_id"`
	ThreadID    string           `json:"thread_id,omitempty"` // the message it replies to
	Seq         int64            `json:"seq"`
	Rev         int64            `json:"rev"`
	Author      Author           `json:"author"`
	Body        string           `json:"body"` // empty when deleted
	Files       []file.Info      `json:"files,omitempty"`
	Mentions    []Mention        `json:"mentions"`
	ClientKey   string           `json:"client_key,omitempty"`
	Replies     int              `json:"replies"`
	LastReplyAt *time.Time       `json:"last_reply_at,omitempty"`
	Actions     []message.Action `json:"actions"` // what the caller may do
	CreatedAt   time.Time        `json:"created_at"`
	EditedAt    *time.Time       `json:"edited_at,omitempty"`
	DeletedAt   *time.Time       `json:"deleted_at,omitempty"`
	// PreparedWith is the author's agent that helped them write it.
	PreparedWith *Helper `json:"prepared_with,omitempty"`
	Reviewed     bool    `json:"reviewed,omitempty"`  // the agent's owner sent it
	Scheduled    bool    `json:"scheduled,omitempty"` // its author left it written before
	// Outside is who is at the other end of its thread, outside of Ahoy.
	Outside string `json:"outside,omitempty"`
	Ours    bool   `json:"ours,omitempty"` // of someone outside who is of the team
	// Delivery is of a message sent to them: waiting, sent or failed.
	Delivery      string `json:"delivery,omitempty"`
	DeliveryError string `json:"delivery_error,omitempty"`
	// Thread sums up its replies, when it has any.
	Thread *Thread `json:"thread,omitempty"`
}

// Thread is the wire representation of what was said in reply to a message.
type Thread struct {
	Authors []Author `json:"authors"` // of the last to write, from the newest
	Last    Reply    `json:"last"`
	Unread  int      `json:"unread"`
}

// Reply is the last one of a thread; its author is the first of them.
type Reply struct {
	ID        string    `json:"id"`
	Seq       int64     `json:"seq"`
	Text      string    `json:"text"` // its beginning; empty when it only has files
	Files     int       `json:"files,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

const replyLen = 200 // characters of a reply that sum it up

// Helper is the wire representation of an agent that helped a person write.
type Helper struct {
	WorkspaceID string `json:"workspace_id"`
	Handle      string `json:"handle"`
	Name        string `json:"name"`
	Deleted     bool   `json:"deleted,omitempty"`
}

// Page is where a list of messages is in the conversation.
type Page struct {
	More bool  `json:"more"` // older ones for a list, newer ones for changes
	Rev  int64 `json:"rev"`  // ask for changes after it
	Seq  int64 `json:"seq"`  // of the last message of the room, threads included
}

// List is the body of the routes that return messages.
type List struct {
	Items []Message `json:"items"`
	Page  Page      `json:"page"`
}

// Unread is what the caller has not read in a room.
type Unread struct {
	RoomID   string `json:"room_id"`
	Messages int    `json:"messages"` // outside of threads
	Mentions int    `json:"mentions"`
	Threads  int    `json:"threads"` // replies in threads of the caller
}

// Latest is the last thing said in a direct message.
type Latest struct {
	RoomID string `json:"room_id"`
	Author Author `json:"author"`
	Last   Reply  `json:"last"`
}

// Activity is the wire representation of something said that is for the caller.
type Activity struct {
	Kind    message.ActivityKind `json:"kind"`
	Unread  bool                 `json:"unread"`
	Message Message              `json:"message"` // the one that calls them, or that began the thread
}

// PostRequest is the body of POST /rooms/:id/messages.
type PostRequest struct {
	Body      string             `json:"body"`
	Files     []identity.FileID  `json:"files"` // uploaded before
	ThreadID  identity.MessageID `json:"thread_id"`
	ClientKey string             `json:"client_key"`
	Outside   bool               `json:"outside"` // send it to who is outside in the thread too
	Steer     bool               `json:"steer"`   // to one's own agent: now, and not when it ends what it is doing
}

// EditRequest is the body of PATCH /rooms/:id/messages/:message.
type EditRequest struct {
	Body string `json:"body"`
}

// ReadRequest is the body of PUT /rooms/:id/read.
type ReadRequest struct {
	Seq      int64              `json:"seq"`
	ThreadID identity.MessageID `json:"thread_id"` // empty for what is outside of threads
}

func authorOf(m message.Message, by room.Named) Author {
	out := Author{Kind: m.AuthorKind(), UserID: m.Writer(), Handle: by.Handle, Name: by.Name, Tool: m.Author.Tool, Deleted: by.Deleted, Bot: by.Bot, Guest: by.Guest, OutsideID: m.OutsiderID}
	if !m.Author.Workspace.IsZero() {
		out.WorkspaceID = m.Author.Workspace.String()
	}
	return out
}

func replyOf(m message.Message) Reply {
	text := []rune(m.Body)
	return Reply{ID: m.ID.String(), Seq: m.Seq, Text: string(text[:min(len(text), replyLen)]), Files: len(m.Files), CreatedAt: m.CreatedAt}
}

func threadOf(t *message.Talk) *Thread {
	if t == nil {
		return nil
	}
	out := &Thread{Unread: t.Unread, Last: replyOf(t.Authors[0].Message)}
	for _, a := range t.Authors {
		out.Authors = append(out.Authors, authorOf(a.Message, a.By))
	}
	return out
}

func toWire(v message.View) Message {
	out := Message{
		ID: v.ID.String(), RoomID: v.Room.String(), Seq: v.Seq, Rev: v.Rev, Body: v.Body, Files: v.Files, Mentions: []Mention{}, ClientKey: v.ClientKey,
		Author: authorOf(v.Message, v.By), Thread: threadOf(v.Talk),
		Replies: v.Replies, LastReplyAt: v.LastReplyAt, Actions: v.Actions,
		CreatedAt: v.CreatedAt, EditedAt: v.EditedAt, DeletedAt: v.DeletedAt, Reviewed: v.Reviewed, Scheduled: v.Scheduled,
		Outside: v.Outside, Ours: v.Ours, Delivery: string(v.Delivery), DeliveryError: v.DeliveryError,
	}
	if !v.PreparedWith.IsZero() {
		out.PreparedWith = &Helper{WorkspaceID: v.PreparedWith.String(), Handle: v.With.Handle, Name: v.With.Name, Deleted: v.With.Deleted}
	}
	if !v.Thread.IsZero() {
		out.ThreadID = v.Thread.String()
	}
	for _, m := range v.Mentions {
		w := Mention{UserID: m.User.String(), Handle: m.Handle}
		if !m.Workspace.IsZero() {
			w.WorkspaceID = m.Workspace.String()
		}
		out.Mentions = append(out.Mentions, w)
	}
	return out
}

func pageToWire(p message.Page) List {
	out := List{Items: make([]Message, len(p.Items)), Page: Page{More: p.More, Rev: p.Rev, Seq: p.Seq}}
	for i, v := range p.Items {
		out.Items[i] = toWire(v)
	}
	return out
}

// place is who calls and the room in the path.
type place struct {
	tenant identity.TenantID
	who    room.Participant
	room   identity.RoomID
}

// target reads the place. A malformed id names nothing.
func target(c fiber.Ctx) (place, error) {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return place{}, err
	}
	id, err := identity.ParseRoomID(c.Params("id"))
	if err != nil {
		return place{}, errx.NotFound("conversation not found")
	}
	return place{tenant: p.Tenant, who: room.Participant{User: p.User}, room: id}, nil
}

func messageTarget(c fiber.Ctx) (place, identity.MessageID, error) {
	at, err := target(c)
	if err != nil {
		return at, identity.MessageID{}, err
	}
	id, err := identity.ParseMessageID(c.Params("message"))
	if err != nil {
		return at, id, errx.NotFound("message not found")
	}
	return at, id, nil
}

func bind(c fiber.Ctx, body any) error {
	if err := c.Bind().JSON(body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	return nil
}

// number reads an optional query parameter; absent is zero.
func number(c fiber.Ctx, name string) (int64, error) {
	raw := c.Query(name)
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 0 {
		return 0, errx.Validation(name + " must be an integer >= 0")
	}
	return n, nil
}

func (h *Handler) list(c fiber.Ctx) error {
	at, err := target(c)
	if err != nil {
		return err
	}
	page, err := httpx.ParsePagination(c)
	if err != nil {
		return err
	}
	r := message.Range{Limit: page.Limit}
	switch c.Query("files") {
	case "":
	case "true":
		r.Files = true
	default:
		return errx.Validation("files must be true, or left out")
	}
	if r.Before, err = number(c, "before"); err != nil {
		return err
	}
	if raw := c.Query("thread"); raw != "" {
		if r.Thread, err = identity.ParseMessageID(raw); err != nil {
			return errx.Validation("thread must be a message id")
		}
	}
	res, err := h.queries.List(c.Context(), at.tenant, at.who, at.room, r)
	if err != nil {
		return err
	}
	return c.JSON(pageToWire(res))
}

func (h *Handler) changes(c fiber.Ctx) error {
	at, err := target(c)
	if err != nil {
		return err
	}
	page, err := httpx.ParsePagination(c)
	if err != nil {
		return err
	}
	after, err := number(c, "after")
	if err != nil {
		return err
	}
	res, err := h.queries.Changes(c.Context(), at.tenant, at.who, at.room, after, page.Limit)
	if err != nil {
		return err
	}
	return c.JSON(pageToWire(res))
}

func (h *Handler) get(c fiber.Ctx) error {
	at, id, err := messageTarget(c)
	if err != nil {
		return err
	}
	v, err := h.queries.Get(c.Context(), at.tenant, at.who, at.room, id)
	if err != nil {
		return err
	}
	return c.JSON(toWire(v))
}

func (h *Handler) post(c fiber.Ctx) error {
	at, err := target(c)
	if err != nil {
		return err
	}
	var body PostRequest
	if err := bind(c, &body); err != nil {
		return err
	}
	v, err := h.commands.Post(c.Context(), at.tenant, at.who, at.room,
		message.Post{Body: body.Body, Files: body.Files, Thread: body.ThreadID, ClientKey: body.ClientKey, ToOutside: body.Outside, Steer: body.Steer})
	if err != nil {
		return err
	}
	httpx.SetLocation(c, "/rooms/"+v.Room.String()+"/messages/"+v.ID.String())
	return c.Status(fiber.StatusCreated).JSON(toWire(v))
}

func (h *Handler) edit(c fiber.Ctx) error {
	at, id, err := messageTarget(c)
	if err != nil {
		return err
	}
	var body EditRequest
	if err := bind(c, &body); err != nil {
		return err
	}
	v, err := h.commands.Edit(c.Context(), at.tenant, at.who, at.room, id, message.Edit(body))
	if err != nil {
		return err
	}
	return c.JSON(toWire(v))
}

func (h *Handler) delete(c fiber.Ctx) error {
	at, id, err := messageTarget(c)
	if err != nil {
		return err
	}
	if err := h.commands.Delete(c.Context(), at.tenant, at.who, at.room, id); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *Handler) file(c fiber.Ctx) error { return h.send(c, h.queries.File) }

func (h *Handler) thumbnail(c fiber.Ctx) error { return h.send(c, h.queries.Thumbnail) }

func (h *Handler) send(c fiber.Ctx, open func(context.Context, identity.TenantID, room.Participant, identity.FileID) (file.Info, io.ReadSeekCloser, error)) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseFileID(c.Params("file"))
	if err != nil {
		return file.NotFound()
	}
	f, content, err := open(c.Context(), p.Tenant, room.Participant{User: p.User}, id)
	if err != nil {
		return err
	}
	return httpx.SendFile(c, httpx.File{Name: f.Name, Type: f.Type, Size: f.Size, Content: content})
}

func (h *Handler) markRead(c fiber.Ctx) error {
	at, err := target(c)
	if err != nil {
		return err
	}
	var body ReadRequest
	if err := bind(c, &body); err != nil {
		return err
	}
	if err := h.commands.MarkRead(c.Context(), at.tenant, at.who.User, at.room, message.Read{Seq: body.Seq, Thread: body.ThreadID}); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// threads returns the threads of the caller.
func (h *Handler) activity(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	page, err := httpx.ParsePagination(c)
	if err != nil {
		return err
	}
	kind, err := message.ParseActivityKind(c.Query("kind"))
	if err != nil {
		return err
	}
	found, err := h.queries.Activity(c.Context(), p.Tenant, p.User, kind, page)
	if err != nil {
		return err
	}
	items := make([]Activity, len(found.Items))
	for i, a := range found.Items {
		items[i] = Activity{Kind: a.Kind, Unread: a.Unread, Message: toWire(a.View)}
	}
	return c.JSON(fiber.Map{"items": items, "page": fiber.Map{"more": found.More}})
}

func (h *Handler) readActivity(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	if err := h.commands.ReadActivity(c.Context(), p.Tenant, p.User); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// Party is the wire representation of who takes part in an exchange.
type Party struct {
	UserID      string `json:"user_id"` // the person, or the agent's owner
	WorkspaceID string `json:"workspace_id,omitempty"`
	Handle      string `json:"handle"`
	Name        string `json:"name"`
	Deleted     bool   `json:"deleted,omitempty"`
}

// Exchange is the wire representation of what two agents said to each other
// about one question. Without message_id it is what they said before each
// question had its thread.
type Exchange struct {
	RoomID    string    `json:"room_id"`
	MessageID string    `json:"message_id,omitempty"`
	From      Party     `json:"from"`
	To        []Party   `json:"to"` // empty when the agent was deleted
	Messages  int       `json:"messages"`
	Answered  bool      `json:"answered"`
	Unread    bool      `json:"unread"`
	At        time.Time `json:"at"`
	LastAt    time.Time `json:"last_at"`
}

func partyOf(p message.Party) Party {
	out := Party{UserID: p.User.String(), Handle: p.Handle, Name: p.Name, Deleted: p.Deleted}
	if !p.Workspace.IsZero() {
		out.WorkspaceID = p.Workspace.String()
	}
	return out
}

// exchanges takes either user_id, someone else, or workspace_id, an agent of
// the caller.
func (h *Handler) exchanges(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	page, err := httpx.ParsePagination(c)
	if err != nil {
		return err
	}
	var with message.ExchangesWith
	if raw := c.Query("user_id"); raw != "" {
		if with.User, err = identity.ParseUserID(raw); err != nil {
			return err
		}
	}
	if raw := c.Query("workspace_id"); raw != "" {
		if with.Workspace, err = identity.ParseWorkspaceID(raw); err != nil {
			return err
		}
	}
	found, err := h.queries.Exchanges(c.Context(), p.Tenant, p.User, with, page)
	if err != nil {
		return err
	}
	items := make([]Exchange, len(found.Items))
	for i, x := range found.Items {
		items[i] = Exchange{
			RoomID: x.Room.String(), From: partyOf(x.Asker), To: []Party{}, Messages: x.Messages, Answered: x.Answered, Unread: x.Unread,
			At: x.At, LastAt: x.LastAt,
		}
		if !x.Root.IsZero() {
			items[i].MessageID = x.Root.String()
		}
		for _, to := range x.To {
			items[i].To = append(items[i].To, partyOf(to))
		}
	}
	return c.JSON(fiber.Map{"items": items, "page": fiber.Map{"more": found.More}})
}

func (h *Handler) latest(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	found, err := h.queries.Latest(c.Context(), p.Tenant, p.User)
	if err != nil {
		return err
	}
	items := make([]Latest, len(found))
	for i, x := range found {
		items[i] = Latest{RoomID: x.Room.String(), Author: authorOf(x.Message, x.By), Last: replyOf(x.Message)}
	}
	return c.JSON(fiber.Map{"items": items})
}

func (h *Handler) unread(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	found, err := h.queries.Unread(c.Context(), p.Tenant, p.User)
	if err != nil {
		return err
	}
	items := make([]Unread, len(found))
	for i, u := range found {
		items[i] = Unread{RoomID: u.Room.String(), Messages: u.Messages, Mentions: u.Mentions, Threads: u.Threads}
	}
	return c.JSON(fiber.Map{"items": items})
}
