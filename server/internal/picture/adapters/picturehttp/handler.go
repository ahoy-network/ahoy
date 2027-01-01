// Package picturehttp exposes pictures over Fiber.
package picturehttp

import (
	"bytes"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/picture"
	"github.com/gofiber/fiber/v3"
)

// Handler serves pictures. It depends only on the Commands/Queries ports.
type Handler struct {
	commands picture.Commands
	queries  picture.Queries
}

// New builds the handler.
func New(commands picture.Commands, queries picture.Queries) *Handler {
	return &Handler{commands: commands, queries: queries}
}

// Register mounts the routes on an authenticated router (e.g. /api/v1). One's
// own picture needs no permission, like the rest of one's own entry.
func (h *Handler) Register(r fiber.Router, guard httpx.Guard) {
	r.Get("/pictures", guard(permission.RoomRead), h.list)
	r.Get("/pictures/:kind/:id", guard(permission.RoomRead), h.get)
	r.Put("/people/me/picture", h.set(mine))
	r.Delete("/people/me/picture", h.remove(mine))
	r.Put("/workspaces/:id/picture", guard(permission.WorkspaceWrite), h.set(agent))
	r.Delete("/workspaces/:id/picture", guard(permission.WorkspaceWrite), h.remove(agent))
	r.Put("/workspaces/:id/mascot", guard(permission.WorkspaceWrite), h.setMascot)
	r.Put("/team/picture", guard(permission.AdminAccess), h.set(team))
	r.Delete("/team/picture", guard(permission.AdminAccess), h.remove(team))
}

// Info is the wire representation of a picture there is. Its content is at
// /pictures/<kind>/<id>?v=<version>, unless it is a mascot, which is all here.
type Info struct {
	Kind    string  `json:"kind"`
	ID      string  `json:"id"`
	Version string  `json:"version"`
	Mascot  *Mascot `json:"mascot,omitempty"`
}

// Mascot is the wire representation of a mascot.
type Mascot struct {
	Character string `json:"character"`
	Color     string `json:"color"`
	Eyes      string `json:"eyes"`
	Extra     string `json:"extra"`
}

func toWire(tenant identity.TenantID, i picture.Info) Info {
	out := Info{Kind: string(i.Subject.Kind), ID: i.Subject.ID(tenant), Version: i.Version}
	if i.Mascot != (picture.Mascot{}) {
		m := Mascot(i.Mascot)
		out.Mascot = &m
	}
	return out
}

type subjectOf func(c fiber.Ctx, p identity.Principal) (picture.Subject, error)

func mine(_ fiber.Ctx, p identity.Principal) (picture.Subject, error) {
	return picture.OfPerson(p.User), nil
}

func agent(c fiber.Ctx, _ identity.Principal) (picture.Subject, error) {
	id, err := identity.ParseWorkspaceID(c.Params("id"))
	return picture.OfAgent(id), err
}

func team(fiber.Ctx, identity.Principal) (picture.Subject, error) { return picture.OfTeam(), nil }

// set takes the file as the body. What it is comes from its content, never
// from the Content-Type.
func (h *Handler) set(of subjectOf) fiber.Handler {
	return func(c fiber.Ctx) error {
		p, err := httpx.PrincipalOf(c)
		if err != nil {
			return err
		}
		subject, err := of(c, p)
		if err != nil {
			return err
		}
		info, err := h.commands.Set(c.Context(), p.Tenant, p.User, subject, picture.Upload{Data: bytes.Clone(c.Body())})
		if err != nil {
			return err
		}
		return c.JSON(toWire(p.Tenant, info))
	}
}

func (h *Handler) setMascot(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseWorkspaceID(c.Params("id"))
	if err != nil {
		return err
	}
	var body Mascot
	if err := c.Bind().JSON(&body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	info, err := h.commands.SetMascot(c.Context(), p.Tenant, p.User, id, picture.Mascot(body))
	if err != nil {
		return err
	}
	return c.JSON(toWire(p.Tenant, info))
}

func (h *Handler) remove(of subjectOf) fiber.Handler {
	return func(c fiber.Ctx) error {
		p, err := httpx.PrincipalOf(c)
		if err != nil {
			return err
		}
		subject, err := of(c, p)
		if err != nil {
			return err
		}
		if err := h.commands.Remove(c.Context(), p.Tenant, p.User, subject); err != nil {
			return err
		}
		return c.SendStatus(fiber.StatusNoContent)
	}
}

func (h *Handler) list(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	found, err := h.queries.List(c.Context(), p.Tenant, p.User)
	if err != nil {
		return err
	}
	out := struct {
		Items []Info `json:"items"`
	}{Items: make([]Info, len(found))}
	for i, x := range found {
		out.Items[i] = toWire(p.Tenant, x)
	}
	return c.JSON(out)
}

func (h *Handler) get(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	subject, err := picture.ParseSubject(p.Tenant, picture.Kind(c.Params("kind")), c.Params("id"))
	if err != nil {
		return err
	}
	found, err := h.queries.Get(c.Context(), p.Tenant, p.User, subject)
	if err != nil {
		return err
	}
	c.Set(fiber.HeaderContentType, found.ContentType)
	c.Set(fiber.HeaderXContentTypeOptions, "nosniff")
	c.Set(fiber.HeaderContentSecurityPolicy, "default-src 'none'")
	// Only the browser of whoever may see it keeps it. A version never changes,
	// but who may see it does.
	cache := "private, no-store"
	if c.Query("v") == found.Version {
		cache = "private, max-age=86400, immutable"
	}
	c.Set(fiber.HeaderCacheControl, cache)
	return c.Send(found.Data)
}
