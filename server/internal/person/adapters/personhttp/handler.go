// Package personhttp exposes the team directory over Fiber.
package personhttp

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/gofiber/fiber/v3"
)

// Handler serves /people/me. It depends only on the Commands/Queries ports.
type Handler struct {
	commands person.Commands
	queries  person.Queries
}

// New builds the handler.
func New(commands person.Commands, queries person.Queries) *Handler {
	return &Handler{commands: commands, queries: queries}
}

// Register mounts the routes on an authenticated router (e.g. /api/v1). One's
// own entry needs no permission.
func (h *Handler) Register(r fiber.Router, _ httpx.Guard) {
	r.Get("/people/me", h.me)
	r.Patch("/people/me", h.changeHandle)
	r.Put("/people/me/profile", h.changeProfile)
	r.Put("/people/me/presence", h.hidePresence)
}

// Person is the wire representation.
type Person struct {
	ID     string `json:"id"`
	Handle string `json:"handle"`
	Email  string `json:"email"`
	Profile
	// LastSeenAt is their last sign-in, or when they joined for whoever may not
	// know more. A page of before Online still shows it.
	LastSeenAt time.Time  `json:"last_seen_at"`
	Online     bool       `json:"online"`
	SeenAt     *time.Time `json:"seen_at,omitempty"` // when they last had Ahoy open, if it is known
	// HidesPresence is told only to them.
	HidesPresence bool `json:"hides_presence,omitempty"`
	Guest         bool `json:"guest,omitempty"` // of the server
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

// PresenceRequest is the body of PUT /people/me/presence.
type PresenceRequest struct {
	Hidden *bool `json:"hidden"`
}

// own is the caller's entry, as they see it.
func own(p person.Person) Person {
	w := toWire(p)
	w.HidesPresence = p.HidesPresence
	return w
}

func toWire(p person.Person) Person {
	return Person{ID: p.User.String(), Handle: p.Handle, Email: p.Email, Profile: Profile(p.Profile), LastSeenAt: p.LastSeenAt}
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
	return c.JSON(own(me))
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
	return c.JSON(own(me))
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
	return c.JSON(own(me))
}

func (h *Handler) hidePresence(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	var body PresenceRequest
	if err := c.Bind().JSON(&body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	if body.Hidden == nil {
		return errx.Validation("say whether it is hidden").WithDetail("field", "hidden")
	}
	me, err := h.commands.HidePresence(c.Context(), p.Tenant, p.User, *body.Hidden)
	if err != nil {
		return err
	}
	return c.JSON(own(me))
}
