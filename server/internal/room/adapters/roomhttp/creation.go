package roomhttp

import (
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/gofiber/fiber/v3"
)

func (h *Handler) registerCreation(r fiber.Router, guard httpx.Guard) {
	r.Get("/rooms/creation", guard(permission.RoomRead), h.mayCreate)
	r.Get("/admin/rooms/creation", guard(permission.AdminAccess), h.creation)
	r.Put("/admin/rooms/creation", guard(permission.AdminAccess), h.setCreation)
}

// Creation is the wire representation of who creates rooms in the team, and the
// body of PUT /admin/rooms/creation.
type Creation struct {
	Who    string            `json:"who"`    // everyone, chosen or admins
	People []identity.UserID `json:"people"` // the chosen ones
}

// MayCreate is the body of GET /rooms/creation.
type MayCreate struct {
	Allowed bool `json:"allowed"`
}

func creationToWire(c room.Creation) Creation {
	return Creation{Who: string(c.Who), People: append([]identity.UserID{}, c.People...)}
}

func (h *Handler) mayCreate(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	allowed, err := h.queries.MayCreate(c.Context(), p.Tenant, p.User)
	if err != nil {
		return err
	}
	return c.JSON(MayCreate{Allowed: allowed && p.Has(permission.RoomWrite)})
}

func (h *Handler) creation(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	got, err := h.queries.Creation(c.Context(), p.Tenant, p.User)
	if err != nil {
		return err
	}
	return c.JSON(creationToWire(got))
}

func (h *Handler) setCreation(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	var body Creation
	if err := bind(c, &body); err != nil {
		return err
	}
	saved, err := h.commands.SetCreation(c.Context(), p.Tenant, p.User, room.Creation{Who: room.Creators(body.Who), People: body.People})
	if err != nil {
		return err
	}
	return c.JSON(creationToWire(saved))
}
