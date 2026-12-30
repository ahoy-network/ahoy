package noticehttp

import (
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/gofiber/fiber/v3"
)

// Placed is a source in the list of the server.
type Placed struct {
	Source
	Room *Place `json:"room"` // null for a private channel that the caller is not in
}

// Place is the channel of a source.
type Place struct {
	ID      string `json:"id"`
	Slug    string `json:"slug"`
	Name    string `json:"name"`
	Manages bool   `json:"manages"` // the caller manages it
}

// PlaceRequest is the body of POST /admin/connectors.
type PlaceRequest struct {
	CreateRequest
	RoomID string `json:"room_id"`
}

// MoveRequest is the body of PUT /admin/connectors/:source/room.
type MoveRequest struct {
	RoomID string `json:"room_id"`
}

func anySource(c fiber.Ctx) (identity.Principal, identity.NoticeSourceID, error) {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return p, identity.NoticeSourceID{}, err
	}
	id, err := identity.ParseNoticeSourceID(c.Params("source"))
	if err != nil {
		return p, id, errx.NotFound("connector not found")
	}
	return p, id, nil
}

func roomOf(id string) (identity.RoomID, error) {
	in, err := identity.ParseRoomID(id)
	if err != nil {
		return in, errx.Validation("room_id is required").WithDetail("field", "room_id")
	}
	return in, nil
}

func (h *Handler) everywhere(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	page, err := httpx.ParsePagination(c)
	if err != nil {
		return err
	}
	found, err := h.admin.Everywhere(c.Context(), p.Tenant, p.User, page)
	if err != nil {
		return err
	}
	out := query.Paginated[Placed]{Items: make([]Placed, len(found.Items)), Page: found.Page}
	for i, v := range found.Items {
		out.Items[i].Source = sourceOf(v.View)
		if v.Place != nil {
			out.Items[i].Room = &Place{ID: v.Place.ID.String(), Slug: v.Place.Slug, Name: v.Place.Name, Manages: v.Manages}
		}
	}
	return c.JSON(out)
}

func (h *Handler) place(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	var body PlaceRequest
	if err := c.Bind().JSON(&body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	in, err := roomOf(body.RoomID)
	if err != nil {
		return err
	}
	return h.issue(c, p, in, body.CreateRequest)
}

func (h *Handler) moveTo(c fiber.Ctx) error {
	p, id, err := anySource(c)
	if err != nil {
		return err
	}
	var body MoveRequest
	if err := c.Bind().JSON(&body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	to, err := roomOf(body.RoomID)
	if err != nil {
		return err
	}
	if err := h.admin.MoveTo(c.Context(), p.Tenant, p.User, id, to); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *Handler) takeOut(c fiber.Ctx) error {
	p, id, err := anySource(c)
	if err != nil {
		return err
	}
	if err := h.admin.TakeOut(c.Context(), p.Tenant, p.User, id); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}
