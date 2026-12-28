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

// Handler serves the context of /rooms/:id and /workspaces/:id. It depends
// only on the Commands/Queries ports.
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
	h.mount(r, guard, "/rooms/:id/context", permission.RoomRead, ofRoom)
	h.mount(r, guard, "/workspaces/:id/context", permission.WorkspaceRead, ofWorkspace)

	r.Get("/context/proposals", guard(permission.RoomRead), h.waiting)

	const proposals = "/rooms/:id/context/proposals"
	r.Get(proposals, guard(permission.RoomRead), h.proposals)
	r.Post(proposals+"/:proposal/approve", guard(permission.ContextWrite), h.approve)
	r.Post(proposals+"/:proposal/reject", guard(permission.ContextWrite), h.reject)
}

func (h *Handler) mount(r fiber.Router, guard httpx.Guard, path string, read permission.Permission, doc document) {
	r.Get(path, guard(read), h.get(doc))
	r.Put(path+"/:section", guard(permission.ContextWrite), h.save(doc))
	r.Post(path+"/:section/revert", guard(permission.ContextWrite), h.revert(doc))
	r.Get(path+"/:section/versions", guard(read), h.versions(doc))
	r.Get(path+"/:section/versions/:version", guard(read), h.version(doc))
}

// Named is the wire representation of whose the document is, or of a person.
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
	Agent    *Named              `json:"agent,omitempty"` // of a workspace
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

// document reads which one the path names. A malformed id names nothing.
type document func(tenant identity.TenantID, id string) (contextdoc.Doc, error)

func ofRoom(tenant identity.TenantID, raw string) (contextdoc.Doc, error) {
	id, err := identity.ParseRoomID(raw)
	if err != nil {
		return contextdoc.Doc{}, errx.NotFound("channel not found")
	}
	return contextdoc.OfRoom(tenant, id), nil
}

func ofWorkspace(tenant identity.TenantID, raw string) (contextdoc.Doc, error) {
	id, err := identity.ParseWorkspaceID(raw)
	if err != nil {
		return contextdoc.Doc{}, errx.NotFound("workspace not found")
	}
	return contextdoc.OfWorkspace(tenant, id), nil
}

// target is who calls and the section in the path.
type target struct {
	doc     contextdoc.Doc
	who     room.Participant
	section contextdoc.Section
}

func (d document) target(c fiber.Ctx) (target, error) {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return target{}, err
	}
	doc, err := d(p.Tenant, c.Params("id"))
	return target{doc: doc, who: room.Participant{User: p.User}, section: contextdoc.Section(c.Params("section"))}, err
}

func bind(c fiber.Ctx, body any) error {
	if err := c.Bind().JSON(body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	return nil
}

func (h *Handler) get(d document) fiber.Handler {
	return func(c fiber.Ctx) error {
		at, err := d.target(c)
		if err != nil {
			return err
		}
		found, err := h.queries.Get(c.Context(), at.doc, at.who)
		if err != nil {
			return err
		}
		out := Document{Sections: make([]Version, len(found.Sections)), Actions: found.Actions}
		if !at.doc.Workspace.IsZero() {
			out.Agent = &Named{Handle: found.Agent.Handle, Name: found.Agent.Name}
		}
		for i, v := range found.Sections {
			out.Sections[i] = toWire(v)
		}
		return c.JSON(out)
	}
}

func (h *Handler) save(d document) fiber.Handler {
	return func(c fiber.Ctx) error {
		at, err := d.target(c)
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
}

func (h *Handler) revert(d document) fiber.Handler {
	return func(c fiber.Ctx) error {
		at, err := d.target(c)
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
}

func (h *Handler) versions(d document) fiber.Handler {
	return func(c fiber.Ctx) error {
		at, err := d.target(c)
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
}

func (h *Handler) version(d document) fiber.Handler {
	return func(c fiber.Ctx) error {
		at, err := d.target(c)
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
}
