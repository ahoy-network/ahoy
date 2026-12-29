// Package pushhttp is the HTTP adapter of the push domain.
package pushhttp

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/push"
	"github.com/gofiber/fiber/v3"
)

// Handler serves a person's own notices.
type Handler struct {
	commands push.Commands
	queries  push.Queries
}

// New returns a Handler.
func New(commands push.Commands, queries push.Queries) *Handler {
	return &Handler{commands: commands, queries: queries}
}

// Register mounts the routes. One's own need no permission.
func (h *Handler) Register(r fiber.Router, _ httpx.Guard) {
	r.Get("/push", h.overview)
	r.Put("/push/preferences", h.setPreferences)
	r.Post("/push/devices", h.add)
	r.Put("/push/devices/:id", h.renew)
	r.Delete("/push/devices/:id", h.remove)
	r.Post("/push/devices/:id/test", h.test)
}

// Device is the wire representation. Its address is not in it.
type Device struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	SeenAt    time.Time `json:"seen_at"`
}

// Preferences are of the server of the route.
type Preferences struct {
	Direct   bool `json:"direct"`
	Mentions bool `json:"mentions"`
	Waiting  bool `json:"waiting"`
}

// Overview is the answer to GET /push.
type Overview struct {
	PublicKey   string      `json:"public_key"`
	Preferences Preferences `json:"preferences"`
	Devices     []Device    `json:"devices"`
}

// Registration is what a browser gives to get notices.
type Registration struct {
	Name     string `json:"name"`
	Endpoint string `json:"endpoint"`
	P256dh   string `json:"p256dh"`
	Auth     string `json:"auth"`
}

func toWire(d push.Device) Device {
	return Device{ID: d.ID.String(), Name: d.Name, CreatedAt: d.CreatedAt, SeenAt: d.SeenAt}
}

func (h *Handler) overview(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	o, err := h.queries.Overview(c.Context(), p.Tenant, p.User)
	if err != nil {
		return err
	}
	out := Overview{PublicKey: o.PublicKey, Preferences: Preferences(o.Preferences), Devices: make([]Device, len(o.Devices))}
	for i, d := range o.Devices {
		out.Devices[i] = toWire(d)
	}
	return c.JSON(out)
}

func read[T any](c fiber.Ctx) (T, error) {
	var body T
	if err := c.Bind().JSON(&body); err != nil {
		return body, errx.Validation("request body must be valid JSON")
	}
	return body, nil
}

func (h *Handler) setPreferences(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	body, err := read[Preferences](c)
	if err != nil {
		return err
	}
	if err := h.commands.SetPreferences(c.Context(), p.Tenant, p.User, push.Preferences(body)); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func input(c fiber.Ctx) (push.Register, error) {
	body, err := read[Registration](c)
	return push.Register{Name: body.Name, Address: push.Address{Endpoint: body.Endpoint, P256dh: body.P256dh, Auth: body.Auth}}, err
}

func (h *Handler) add(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	in, err := input(c)
	if err != nil {
		return err
	}
	d, err := h.commands.Register(c.Context(), p.Tenant, p.User, p.Session, in)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(toWire(d))
}

// device returns the caller and the device of the route.
func device(c fiber.Ctx) (identity.Principal, identity.PushDeviceID, error) {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return p, identity.PushDeviceID{}, err
	}
	id, err := identity.ParsePushDeviceID(c.Params("id"))
	return p, id, err
}

func (h *Handler) renew(c fiber.Ctx) error {
	p, id, err := device(c)
	if err != nil {
		return err
	}
	in, err := input(c)
	if err != nil {
		return err
	}
	d, err := h.commands.Renew(c.Context(), p.Tenant, p.User, p.Session, id, in)
	if err != nil {
		return err
	}
	return c.JSON(toWire(d))
}

func (h *Handler) remove(c fiber.Ctx) error {
	p, id, err := device(c)
	if err != nil {
		return err
	}
	if err := h.commands.Remove(c.Context(), p.Tenant, p.User, id); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *Handler) test(c fiber.Ctx) error {
	p, id, err := device(c)
	if err != nil {
		return err
	}
	if err := h.commands.Test(c.Context(), p.Tenant, p.User, id); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}
