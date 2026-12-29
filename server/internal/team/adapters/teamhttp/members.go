package teamhttp

import (
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/gofiber/fiber/v3"
)

// Register mounts the routes on an authenticated router (e.g. /api/v1). Leaving
// needs no permission.
func (h *Handler) Register(r fiber.Router, guard httpx.Guard) {
	r.Patch("/team", guard(permission.AdminAccess), h.rename)
	r.Get("/team/members", guard(permission.RoomRead), h.members)
	r.Patch("/team/members/:user", guard(permission.AdminAccess), h.changeRole)
	r.Delete("/team/members/:user", guard(permission.AdminAccess), h.expel)
	r.Post("/team/leave", h.leave)
	h.registerInvitations(r, guard)
}

// Member is someone in the team. Name and Email are what the identity provider
// knows, for whoever has not entered yet and has no profile.
type Member struct {
	UserID string `json:"user_id"`
	Name   string `json:"name"`
	Email  string `json:"email"`
	Role   string `json:"role"` // empty when they hold none
	// Manageable is that the caller may change their role or take them out.
	Manageable bool `json:"manageable"`
}

// RenameRequest is the body of PATCH /team.
type RenameRequest struct {
	Name string `json:"name"`
}

// RoleRequest is the body of PATCH /team/members/:user.
type RoleRequest struct {
	Role string `json:"role"`
}

// LeaveRequest is the body of POST /team/leave. Heir is who becomes the owner,
// when the only one leaves; the last person says delete.
type LeaveRequest struct {
	Heir   string `json:"heir"`
	Delete bool   `json:"delete"`
}

func (h *Handler) members(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	found, err := h.places.Colleagues(c.Context(), p.Tenant)
	if err != nil {
		return err
	}
	mine := ""
	for _, x := range found {
		if x.User == p.User {
			mine = x.Role
		}
	}
	items := make([]Member, len(found))
	for i, x := range found {
		items[i] = Member{
			UserID: x.User.String(), Name: x.Name, Email: x.Email, Role: x.Role,
			Manageable: x.User != p.User && team.MayManage(mine, x.Role),
		}
	}
	return c.JSON(fiber.Map{"items": items})
}

func (h *Handler) rename(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	var body RenameRequest
	if err := bind(c, &body); err != nil {
		return err
	}
	if _, err := h.commands.Rename(c.Context(), p.Tenant, p.User, team.Rename(body)); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *Handler) changeRole(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	user, err := identity.ParseUserID(c.Params("user"))
	if err != nil {
		return err
	}
	var body RoleRequest
	if err := bind(c, &body); err != nil {
		return err
	}
	if err := h.commands.ChangeRole(c.Context(), p.Tenant, p.User, user, team.ChangeRole(body)); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *Handler) expel(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	user, err := identity.ParseUserID(c.Params("user"))
	if err != nil {
		return err
	}
	if err := h.commands.Expel(c.Context(), p.Tenant, p.User, user); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *Handler) leave(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	var body LeaveRequest
	if err := bind(c, &body); err != nil {
		return err
	}
	input := team.Leave{Delete: body.Delete}
	if body.Heir != "" {
		if input.Heir, err = identity.ParseUserID(body.Heir); err != nil {
			return err
		}
	}
	if err := h.commands.Leave(c.Context(), p.Tenant, p.User, input); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}
