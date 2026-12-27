// Package workspacekeyhttp exposes the keys of a workspace over Fiber.
package workspacekeyhttp

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey"
	"github.com/gofiber/fiber/v3"
)

// Handler serves /workspaces/:id/keys. It depends only on the Commands/Queries ports.
type Handler struct {
	commands workspacekey.Commands
	queries  workspacekey.Queries
}

// New builds the handler.
func New(commands workspacekey.Commands, queries workspacekey.Queries) *Handler {
	return &Handler{commands: commands, queries: queries}
}

// Register mounts the routes on an authenticated router (e.g. /api/v1).
func (h *Handler) Register(r fiber.Router, guard httpx.Guard) {
	r.Get("/workspaces/:id/keys", guard(permission.WorkspaceRead), h.list)
	r.Post("/workspaces/:id/keys", guard(permission.WorkspaceWrite), h.create)
	r.Delete("/workspaces/:id/keys/:key", guard(permission.WorkspaceWrite), h.revoke)
}

// Key is the wire representation. The secret is not in it.
type Key struct {
	ID          string     `json:"id"`
	WorkspaceID string     `json:"workspace_id"`
	Name        string     `json:"name"`
	Hint        string     `json:"hint"` // the last characters of the secret
	CreatedAt   time.Time  `json:"created_at"`
	LastUsedAt  *time.Time `json:"last_used_at"`
	RevokedAt   *time.Time `json:"revoked_at"`
}

// Issued is the answer to creating a key: the only time its secret is shown.
type Issued struct {
	Key
	Secret string `json:"secret"`
}

// CreateRequest is the body of POST /workspaces/:id/keys.
type CreateRequest struct {
	Name string `json:"name"`
}

func toWire(k workspacekey.Key) Key {
	return Key{
		ID: k.ID.String(), WorkspaceID: k.Workspace.String(), Name: k.Name, Hint: k.Hint,
		CreatedAt: k.CreatedAt, LastUsedAt: k.LastUsedAt, RevokedAt: k.RevokedAt,
	}
}

func notFound() error { return errx.NotFound("workspace not found") }

func (h *Handler) list(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseWorkspaceID(c.Params("id"))
	if err != nil {
		return notFound()
	}
	page, err := httpx.ParsePagination(c)
	if err != nil {
		return err
	}
	res, err := h.queries.List(c.Context(), p.Tenant, p.User, id, page)
	if err != nil {
		return err
	}
	out := query.Paginated[Key]{Items: make([]Key, 0, len(res.Items)), Page: res.Page}
	for _, k := range res.Items {
		out.Items = append(out.Items, toWire(k))
	}
	return c.JSON(out)
}

func (h *Handler) create(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseWorkspaceID(c.Params("id"))
	if err != nil {
		return notFound()
	}
	var body CreateRequest
	if err := c.Bind().JSON(&body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	issued, err := h.commands.Create(c.Context(), p.Tenant, p.User, id, workspacekey.Create{Name: body.Name})
	if err != nil {
		return err
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.Status(fiber.StatusCreated).JSON(Issued{Key: toWire(issued.Key), Secret: issued.Secret})
}

func (h *Handler) revoke(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseWorkspaceID(c.Params("id"))
	if err != nil {
		return notFound()
	}
	key, err := identity.ParseWorkspaceKeyID(c.Params("key"))
	if err != nil {
		return errx.NotFound("workspace key not found")
	}
	k, err := h.commands.Revoke(c.Context(), p.Tenant, p.User, id, key)
	if err != nil {
		return err
	}
	return c.JSON(toWire(k))
}
