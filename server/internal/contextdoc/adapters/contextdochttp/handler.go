// Package contextdochttp exposes the context use cases over Fiber. The author
// is always the person who calls: nobody can write as an agent through it.
package contextdochttp

import (
	"strconv"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/gofiber/fiber/v3"
)

// Handler serves the context of /rooms/:id. It depends only on the
// Commands/Queries ports.
type Handler struct {
	commands contextdoc.Commands
	queries  contextdoc.Queries
}

// New builds the handler.
func New(commands contextdoc.Commands, queries contextdoc.Queries) *Handler {
	return &Handler{commands: commands, queries: queries}
}

// Register mounts the routes on an authenticated router (e.g. /api/v1).
func (h *Handler) Register(r fiber.Router, guard httpx.Guard) {
	const path = "/rooms/:id/context"
	r.Get(path, guard(permission.RoomRead), h.get)
	r.Put(path+"/:section", guard(permission.ContextWrite), h.save)
	r.Post(path+"/:section/revert", guard(permission.ContextWrite), h.revert)
	r.Get(path+"/:section/versions", guard(permission.RoomRead), h.versions)
	r.Get(path+"/:section/versions/:version", guard(permission.RoomRead), h.version)

	r.Get("/context/proposals", guard(permission.RoomRead), h.waiting)

	const proposals = path + "/proposals"
	r.Get(proposals, guard(permission.RoomRead), h.proposals)
	r.Post(proposals+"/:proposal/approve", guard(permission.ContextWrite), h.approve)
	r.Post(proposals+"/:proposal/reject", guard(permission.ContextWrite), h.reject)
}

// Named is the wire representation of a person.
type Named struct {
	Handle string `json:"handle"`
	Name   string `json:"name"`
}

// Author is the wire representation of who wrote a version.
type Author struct {
	Kind        string `json:"kind"`    // person or agent
	UserID      string `json:"user_id"` // the person, or the agent's owner
	WorkspaceID string `json:"workspace_id,omitempty"`
	Handle      string `json:"handle"`
	Name        string `json:"name"`
	Tool        string `json:"tool,omitempty"`
	Deleted     bool   `json:"deleted,omitempty"` // an agent whose workspace was deleted
}

// Version is the wire representation of a section's text. Version 0 is a
// section nobody has written: it has no author.
type Version struct {
	Section      contextdoc.Section `json:"section"`
	Version      int64              `json:"version"`
	Body         *string            `json:"body,omitempty"` // absent in the history
	Author       *Author            `json:"author,omitempty"`
	RevertedFrom int64              `json:"reverted_from,omitempty"` // the version it brought back
	ApprovedBy   *Named             `json:"approved_by,omitempty"`   // who accepted what the agent proposed
	CreatedAt    *time.Time         `json:"created_at,omitempty"`
}

// Document is the body of GET /rooms/:id/context.
type Document struct {
	Sections []Version           `json:"sections"`
	Actions  []contextdoc.Action `json:"actions"` // what the caller may do
}

// SaveRequest is the body of PUT /rooms/:id/context/:section.
type SaveRequest struct {
	BaseVersion int64  `json:"base_version"`
	Body        string `json:"body"`
}

// RevertRequest is the body of POST /rooms/:id/context/:section/revert.
type RevertRequest struct {
	BaseVersion int64 `json:"base_version"`
	Version     int64 `json:"version"`
}

// describe is a version without its text.
func describe(v contextdoc.View) Version {
	out := Version{Section: v.Section, Version: v.Number, RevertedFrom: v.RevertedFrom}
	if v.Number == 0 {
		return out
	}
	at := v.CreatedAt
	out.CreatedAt = &at
	author := authorOf(v.Author, v.By)
	out.Author = &author
	if !v.ApprovedBy.IsZero() {
		out.ApprovedBy = &Named{Handle: v.Approver.Handle, Name: v.Approver.Name}
	}
	return out
}

func authorOf(a contextdoc.Author, by room.Named) Author {
	out := Author{Kind: string(room.KindPerson), UserID: a.User.String(), Handle: by.Handle, Name: by.Name, Tool: a.Tool, Deleted: by.Deleted}
	if !a.Workspace.IsZero() {
		out.Kind, out.WorkspaceID = string(room.KindAgent), a.Workspace.String()
	}
	return out
}

func toWire(v contextdoc.View) Version {
	out, body := describe(v), v.Body
	out.Body = &body
	return out
}

// target is who calls, and the room and section in the path.
type target struct {
	doc     contextdoc.Doc
	who     room.Participant
	section contextdoc.Section
}

func targetOf(c fiber.Ctx) (target, error) {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return target{}, err
	}
	id, err := identity.ParseRoomID(c.Params("id"))
	if err != nil {
		return target{}, errx.NotFound("channel not found")
	}
	return target{
		doc: contextdoc.OfRoom(p.Tenant, id), who: room.Participant{User: p.User}, section: contextdoc.Section(c.Params("section")),
	}, nil
}

func bind(c fiber.Ctx, body any) error {
	if err := c.Bind().JSON(body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	return nil
}

func (h *Handler) get(c fiber.Ctx) error {
	at, err := targetOf(c)
	if err != nil {
		return err
	}
	found, err := h.queries.Get(c.Context(), at.doc, at.who)
	if err != nil {
		return err
	}
	out := Document{Sections: make([]Version, len(found.Sections)), Actions: found.Actions}
	for i, v := range found.Sections {
		out.Sections[i] = toWire(v)
	}
	return c.JSON(out)
}

func (h *Handler) save(c fiber.Ctx) error {
	at, err := targetOf(c)
	if err != nil {
		return err
	}
	var body SaveRequest
	if err := bind(c, &body); err != nil {
		return err
	}
	saved, err := h.commands.Save(c.Context(), at.doc, at.who, at.section, contextdoc.Save{Base: body.BaseVersion, Body: body.Body})
	if err != nil {
		return err
	}
	return c.JSON(toWire(saved.View))
}

func (h *Handler) revert(c fiber.Ctx) error {
	at, err := targetOf(c)
	if err != nil {
		return err
	}
	var body RevertRequest
	if err := bind(c, &body); err != nil {
		return err
	}
	v, err := h.commands.Revert(c.Context(), at.doc, at.who, at.section, contextdoc.Revert{Base: body.BaseVersion, Version: body.Version})
	if err != nil {
		return err
	}
	return c.JSON(toWire(v))
}

func (h *Handler) versions(c fiber.Ctx) error {
	at, err := targetOf(c)
	if err != nil {
		return err
	}
	page, err := httpx.ParsePagination(c)
	if err != nil {
		return err
	}
	found, err := h.queries.Versions(c.Context(), at.doc, at.who, at.section, page)
	if err != nil {
		return err
	}
	out := query.Paginated[Version]{Items: make([]Version, len(found.Items)), Page: found.Page}
	for i, v := range found.Items {
		out.Items[i] = describe(v)
	}
	return c.JSON(out)
}

func (h *Handler) version(c fiber.Ctx) error {
	at, err := targetOf(c)
	if err != nil {
		return err
	}
	number, err := strconv.ParseInt(c.Params("version"), 10, 64)
	if err != nil {
		return errx.NotFound("version not found")
	}
	v, err := h.queries.Version(c.Context(), at.doc, at.who, at.section, number)
	if err != nil {
		return err
	}
	return c.JSON(toWire(v))
}
