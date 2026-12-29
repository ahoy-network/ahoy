// Package connectedapphttp shows a person the apps that act for them.
package connectedapphttp

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/connectedapp"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/gofiber/fiber/v3"
)

// Handler serves /connected-apps.
type Handler struct {
	commands connectedapp.Commands
	queries  connectedapp.Queries
	address  string
}

// New builds the handler. The address is what people give to an app, empty when
// this installation lets none in.
func New(commands connectedapp.Commands, queries connectedapp.Queries, address string) *Handler {
	return &Handler{commands: commands, queries: queries, address: address}
}

// Register mounts the routes on an authenticated router (e.g. /api/v1). One's
// own apps need no permission.
func (h *Handler) Register(r fiber.Router, _ httpx.Guard) {
	r.Get("/connected-apps", h.list)
	r.Delete("/connected-apps/:id", h.disconnect)
}

// App is the wire representation.
type App struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	ConnectedAt time.Time `json:"connected_at"`
	LastUsedAt  time.Time `json:"last_used_at"`
}

// List is the body of GET /connected-apps: one per app the server lets in, so
// it has no pages.
type List struct {
	Address string `json:"address"`
	Items   []App  `json:"items"`
}

func (h *Handler) list(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	there, err := h.queries.List(c.Context(), p.Tenant, p.User)
	if err != nil {
		return err
	}
	out := List{Address: h.address, Items: make([]App, len(there))}
	for i, a := range there {
		out.Items[i] = App{ID: a.ID.String(), Name: a.Name, ConnectedAt: a.ConnectedAt, LastUsedAt: a.LastUsedAt}
	}
	return c.JSON(out)
}

func (h *Handler) disconnect(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseConnectedAppID(c.Params("id"))
	if err != nil {
		return errx.NotFound("connected app not found")
	}
	if _, err := h.commands.Disconnect(c.Context(), p.Tenant, p.User, id); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}
