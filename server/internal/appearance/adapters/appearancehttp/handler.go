// Package appearancehttp is the HTTP adapter of the appearance domain.
package appearancehttp

import (
	"github.com/ahoy-network/ahoy/server/internal/appearance"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/gofiber/fiber/v3"
)

// Handler serves how Ahoy looks for the caller.
type Handler struct {
	commands appearance.Commands
	queries  appearance.Queries
}

// New returns a Handler.
func New(commands appearance.Commands, queries appearance.Queries) *Handler {
	return &Handler{commands: commands, queries: queries}
}

// Register mounts the routes. One's own need no permission.
func (h *Handler) Register(r fiber.Router, _ httpx.Guard) {
	r.Get("/appearance", h.get)
	r.Put("/appearance", h.put)
}

// Appearance is the wire representation.
type Appearance struct {
	Theme string `json:"theme"`
}

func (h *Handler) get(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	a, err := h.queries.Of(c.Context(), p.User)
	if err != nil {
		return err
	}
	return c.JSON(Appearance(a))
}

func (h *Handler) put(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	var body Appearance
	if err := c.Bind().JSON(&body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	if err := h.commands.Choose(c.Context(), p.Tenant, p.User, appearance.Appearance(body)); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}
