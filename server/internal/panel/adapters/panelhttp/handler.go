// Package panelhttp exposes the panels of a room over Fiber.
package panelhttp

import (
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/panel"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/gofiber/fiber/v3"
)

// Handler serves /rooms/:id/panels.
type Handler struct {
	commands panel.Commands
	queries  panel.Queries
}

// New builds the handler.
func New(commands panel.Commands, queries panel.Queries) *Handler {
	return &Handler{commands: commands, queries: queries}
}

// Register mounts the routes on an authenticated router (e.g. /api/v1).
func (h *Handler) Register(r fiber.Router, guard httpx.Guard) {
	r.Get("/rooms/:id/panels", guard(permission.RoomRead), h.list)
	r.Put("/rooms/:id/panels/:source/:page", guard(permission.RoomWrite), h.set)
}

// Panel is the wire representation.
type Panel struct {
	Source    string `json:"source"`
	Page      string `json:"page"`
	Name      string `json:"name"`
	Connector string `json:"connector"` // the name of who it is of
	Shown     bool   `json:"shown"`
	Guests    bool   `json:"guests"` // they see it too
}

// Panels is every one that the caller finds in a room.
type Panels struct {
	Items []Panel `json:"items"`
}

// SetPanel is the body of PUT /rooms/:id/panels/:source/:page.
type SetPanel struct {
	Shown  bool `json:"shown"`
	Guests bool `json:"guests"`
}

func toWire(v panel.View) Panel {
	return Panel{Source: v.Source.String(), Page: v.Page, Name: v.Name, Connector: v.Connector, Shown: v.Shown, Guests: v.Guests}
}

func (h *Handler) list(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	in, err := identity.ParseRoomID(c.Params("id"))
	if err != nil {
		return err
	}
	all, err := h.queries.List(c.Context(), p.Tenant, p.User, in)
	if err != nil {
		return err
	}
	out := Panels{Items: make([]Panel, len(all))}
	for i, v := range all {
		out.Items[i] = toWire(v)
	}
	return c.JSON(out)
}

func (h *Handler) set(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	in, err := identity.ParseRoomID(c.Params("id"))
	if err != nil {
		return err
	}
	source, err := identity.ParseNoticeSourceID(c.Params("source"))
	if err != nil {
		return panel.NotFound()
	}
	var body SetPanel
	if err := c.Bind().JSON(&body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	v, err := h.commands.Set(c.Context(), p.Tenant, p.User, in, panel.Set{
		Ref: panel.Ref{Source: source, Page: c.Params("page")}, Shown: body.Shown, Guests: body.Guests,
	})
	if err != nil {
		return err
	}
	return c.JSON(toWire(v))
}
