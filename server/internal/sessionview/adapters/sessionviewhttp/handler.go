// Package sessionviewhttp lets the owner of an agent look at its session, as
// server-sent events.
package sessionviewhttp

import (
	"bufio"
	"strconv"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/sessionview"
	"github.com/gofiber/fiber/v3"
)

// Handler serves GET /workspaces/:id/session.
type Handler struct {
	queries sessionview.Queries
	opts    httpx.StreamOptions
}

// New builds the handler.
func New(queries sessionview.Queries, opts httpx.StreamOptions) *Handler {
	return &Handler{queries: queries, opts: opts}
}

// Register mounts the route on an authenticated router (e.g. /api/v1).
func (h *Handler) Register(r fiber.Router, guard httpx.Guard) {
	r.Get("/workspaces/:id/session", guard(permission.WorkspaceRead), h.look)
}

func (h *Handler) look(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseWorkspaceID(c.Params("id"))
	if err != nil {
		return errx.NotFound("workspace not found") // a malformed id names nothing
	}
	entries := 0
	if raw := c.Query("entries"); raw != "" {
		if entries, err = strconv.Atoi(raw); err != nil || entries < 1 {
			return errx.Validation("entries must be a positive number").WithDetail("field", "entries")
		}
	}
	v, err := h.queries.Look(c.Context(), p.Tenant, p.User, id, entries)
	if err != nil {
		return err
	}
	return httpx.SendStream(c, httpx.Stream{
		StreamOptions: h.opts, Ready: v.Ready(), Done: v.Done(), Close: v.Close,
		Write: func(w *bufio.Writer) {
			for _, u := range v.Take() {
				httpx.WriteEvent(w, "session", u)
			}
		},
	})
}
