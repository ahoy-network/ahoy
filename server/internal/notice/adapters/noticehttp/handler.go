// Package noticehttp exposes notices over Fiber: who manages a room decides
// which systems send them, and those systems post to an address of their own.
package noticehttp

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/gofiber/fiber/v3"
)

// Handler serves /rooms/:id/notices and the addresses of the sources.
type Handler struct {
	commands  notice.Commands
	queries   notice.Queries
	publicURL string
}

// New builds the handler.
func New(commands notice.Commands, queries notice.Queries, publicURL string) *Handler {
	return &Handler{commands: commands, queries: queries, publicURL: publicURL}
}

// Register mounts the routes on an authenticated router (e.g. /api/v1).
func (h *Handler) Register(r fiber.Router, guard httpx.Guard) {
	r.Get("/rooms/:id/notices", guard(permission.RoomRead), h.list)
	r.Post("/rooms/:id/notices", guard(permission.RoomWrite), h.create)
	r.Delete("/rooms/:id/notices/:source", guard(permission.RoomWrite), h.remove)
}

// Source is the wire representation, without its address.
type Source struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Hint       string     `json:"hint"` // the last characters of its address
	By         string     `json:"by"`   // the name of who set it up
	Silent     bool       `json:"silent"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
}

// Issued is the answer to creating one: the only time its address is shown.
type Issued struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

// CreateRequest is the body of POST /rooms/:id/notices.
type CreateRequest struct {
	Name string `json:"name"`
}

func target(c fiber.Ctx) (identity.Principal, identity.RoomID, error) {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return p, identity.RoomID{}, err
	}
	id, err := identity.ParseRoomID(c.Params("id"))
	if err != nil {
		return p, id, errx.NotFound("conversation not found")
	}
	return p, id, nil
}

func (h *Handler) list(c fiber.Ctx) error {
	p, in, err := target(c)
	if err != nil {
		return err
	}
	page, err := httpx.ParsePagination(c)
	if err != nil {
		return err
	}
	found, err := h.queries.List(c.Context(), p.Tenant, p.User, in, page)
	if err != nil {
		return err
	}
	out := query.Paginated[Source]{Items: make([]Source, len(found.Items)), Page: found.Page}
	for i, v := range found.Items {
		by := v.By.Name
		if by == "" {
			by = v.By.Handle
		}
		out.Items[i] = Source{ID: v.ID.String(), Name: v.Name, Hint: v.Hint, By: by, Silent: v.Silent, CreatedAt: v.CreatedAt, LastUsedAt: v.LastUsedAt}
	}
	return c.JSON(out)
}

func (h *Handler) create(c fiber.Ctx) error {
	p, in, err := target(c)
	if err != nil {
		return err
	}
	var body CreateRequest
	if err := c.Bind().JSON(&body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	issued, err := h.commands.Create(c.Context(), p.Tenant, p.User, in, notice.Create{Name: body.Name})
	if err != nil {
		return err
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.Status(fiber.StatusCreated).JSON(Issued{ID: issued.Source.ID.String(), Name: issued.Source.Name, URL: h.publicURL + httpx.Hooks + issued.Secret})
}

func (h *Handler) remove(c fiber.Ctx) error {
	p, in, err := target(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseNoticeSourceID(c.Params("source"))
	if err != nil {
		return errx.NotFound("notices not found")
	}
	if err := h.commands.Remove(c.Context(), p.Tenant, p.User, in, id); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// Receive takes a notice at httpx.Hooks + :secret. It answers "ok", as the
// addresses of Slack do.
func (h *Handler) Receive(c fiber.Ctx) error {
	if err := h.commands.Receive(c.Context(), c.Params("secret"), notice.Send{Body: c.Body(), Key: c.Get("Idempotency-Key")}); err != nil {
		return err
	}
	return c.SendString("ok")
}
