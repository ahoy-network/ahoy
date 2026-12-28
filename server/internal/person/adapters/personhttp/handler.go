// Package personhttp exposes the team directory over Fiber.
package personhttp

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/gofiber/fiber/v3"
)

// Handler serves /people. It depends only on the Commands/Queries ports.
type Handler struct {
	commands person.Commands
	queries  person.Queries
}

// New builds the handler.
func New(commands person.Commands, queries person.Queries) *Handler {
	return &Handler{commands: commands, queries: queries}
}

// Register mounts the routes on an authenticated router (e.g. /api/v1). The
// directory comes with reading rooms: it is who you find in them. One's own
// entry needs no permission.
func (h *Handler) Register(r fiber.Router, guard httpx.Guard) {
	r.Get("/people", guard(permission.RoomRead), h.list)
	r.Get("/people/me", h.me)
	r.Patch("/people/me", h.changeHandle)
	r.Put("/people/me/profile", h.changeProfile)
}

// Person is the wire representation.
type Person struct {
	ID     string `json:"id"`
	Handle string `json:"handle"`
	Email  string `json:"email"`
	Profile
	LastSeenAt time.Time `json:"last_seen_at"`
}

// Profile is what a person says of themselves, and the body of
// PUT /people/me/profile. Timezone is a name like "America/Lima".
type Profile struct {
	Name     string `json:"name"`
	Title    string `json:"title"`
	Status   string `json:"status"`
	Location string `json:"location"`
	Timezone string `json:"timezone"`
	About    string `json:"about"`
}

// ChangeHandleRequest is the body of PATCH /people/me.
type ChangeHandleRequest struct {
	Handle string `json:"handle"`
}

func toWire(p person.Person) Person {
	return Person{ID: p.User.String(), Handle: p.Handle, Email: p.Email, Profile: Profile(p.Profile), LastSeenAt: p.LastSeenAt}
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
	res, err := h.queries.List(c.Context(), p.Tenant, page)
	if err != nil {
		return err
	}
	out := query.Paginated[Person]{Items: make([]Person, 0, len(res.Items)), Page: res.Page}
	for _, x := range res.Items {
		out.Items = append(out.Items, toWire(x))
	}
	return c.JSON(out)
}

func (h *Handler) me(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	me, err := h.queries.Get(c.Context(), p.Tenant, p.User)
	if err != nil {
		return err
	}
	return c.JSON(toWire(me))
}

func (h *Handler) changeHandle(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	var body ChangeHandleRequest
	if err := c.Bind().JSON(&body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	me, err := h.commands.ChangeHandle(c.Context(), p.Tenant, p.User, person.ChangeHandle{Handle: body.Handle})
	if err != nil {
		return err
	}
	return c.JSON(toWire(me))
}

func (h *Handler) changeProfile(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	var body Profile
	if err := c.Bind().JSON(&body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	me, err := h.commands.ChangeProfile(c.Context(), p.Tenant, p.User, person.Profile(body))
	if err != nil {
		return err
	}
	return c.JSON(toWire(me))
}
