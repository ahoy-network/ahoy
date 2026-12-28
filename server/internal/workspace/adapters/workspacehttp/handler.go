// Package workspacehttp exposes the workspace use cases over Fiber.
package workspacehttp

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/gofiber/fiber/v3"
)

// Handler serves /workspaces. It depends only on the Commands/Queries ports.
type Handler struct {
	commands workspace.Commands
	queries  workspace.Queries
}

// New builds the handler.
func New(commands workspace.Commands, queries workspace.Queries) *Handler {
	return &Handler{commands: commands, queries: queries}
}

// Register mounts the routes on an authenticated router (e.g. /api/v1).
func (h *Handler) Register(r fiber.Router, guard httpx.Guard) {
	r.Post("/workspaces", guard(permission.WorkspaceWrite), h.create)
	r.Get("/workspaces", guard(permission.WorkspaceRead), h.list)
	r.Get("/workspaces/:id", guard(permission.WorkspaceRead), h.get)
	r.Patch("/workspaces/:id", guard(permission.WorkspaceWrite), h.update)
	r.Delete("/workspaces/:id", guard(permission.WorkspaceWrite), h.delete)
}

// Workspace is the wire representation.
type Workspace struct {
	ID            string    `json:"id"`
	OwnerID       string    `json:"owner_id"`
	Handle        string    `json:"handle"`
	Name          string    `json:"name"`
	Description   string    `json:"description"`
	Visibility    string    `json:"visibility"`
	WakePolicy    string    `json:"wake_policy"`
	Paused        bool      `json:"paused"`
	ShowSession   bool      `json:"show_session"`
	ReviewAnswers bool      `json:"review_answers"`
	Files         string    `json:"files"` // free, ask or none; the team's rule applies when it is stricter
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// CreateRequest is the body of POST /workspaces.
type CreateRequest struct {
	Handle      string `json:"handle"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Visibility  string `json:"visibility"`
}

// UpdateRequest is the body of PATCH /workspaces/:id. Absent fields do not
// change; the handle never does.
type UpdateRequest struct {
	Name          *string               `json:"name"`
	Description   *string               `json:"description"`
	Visibility    *workspace.Visibility `json:"visibility"`
	WakePolicy    *workspace.WakePolicy `json:"wake_policy"`
	Paused        *bool                 `json:"paused"`
	ShowSession   *bool                 `json:"show_session"`
	ReviewAnswers *bool                 `json:"review_answers"`
	Files         *file.AgentRule       `json:"files"`
}

func toWire(w workspace.Workspace) Workspace {
	return Workspace{
		ID: w.ID.String(), OwnerID: w.Owner.String(), Handle: w.Handle, Name: w.Name,
		Description: w.Description, Visibility: string(w.Visibility), WakePolicy: string(w.WakePolicy), Paused: w.Paused, ShowSession: w.ShowSession, ReviewAnswers: w.ReviewAnswers, Files: string(w.Files),
		CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt,
	}
}

func (h *Handler) create(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	var body CreateRequest
	if err := c.Bind().JSON(&body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	w, err := h.commands.Create(c.Context(), p.Tenant, p.User, workspace.Create{
		Handle: body.Handle, Name: body.Name, Description: body.Description, Visibility: workspace.Visibility(body.Visibility),
	})
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(toWire(w))
}

func (h *Handler) list(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	page, err := httpx.ParsePagination(c)
	if err != nil {
		return err
	}
	res, err := h.queries.List(c.Context(), p.Tenant, p.User, page)
	if err != nil {
		return err
	}
	out := query.Paginated[Workspace]{Items: make([]Workspace, 0, len(res.Items)), Page: res.Page}
	for _, w := range res.Items {
		out.Items = append(out.Items, toWire(w))
	}
	return c.JSON(out)
}

func (h *Handler) get(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseWorkspaceID(c.Params("id"))
	if err != nil {
		return errx.NotFound("workspace not found") // a malformed id names nothing
	}
	w, err := h.queries.Get(c.Context(), p.Tenant, p.User, id)
	if err != nil {
		return err
	}
	return c.JSON(toWire(w))
}

func (h *Handler) update(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseWorkspaceID(c.Params("id"))
	if err != nil {
		return errx.NotFound("workspace not found")
	}
	var body UpdateRequest
	if err := c.Bind().JSON(&body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	w, err := h.commands.Update(c.Context(), p.Tenant, p.User, id, workspace.Update(body))
	if err != nil {
		return err
	}
	return c.JSON(toWire(w))
}

func (h *Handler) delete(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseWorkspaceID(c.Params("id"))
	if err != nil {
		return errx.NotFound("workspace not found")
	}
	if err := h.commands.Delete(c.Context(), p.Tenant, p.User, id); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}
