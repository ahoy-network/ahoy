// Package schedulehttp exposes the messages for later over Fiber. Each person
// sees and deletes only their own.
package schedulehttp

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/schedule"
	"github.com/gofiber/fiber/v3"
)

// Handler serves /rooms/:id/schedules.
type Handler struct {
	commands schedule.Commands
	queries  schedule.Queries
}

// New builds the handler.
func New(commands schedule.Commands, queries schedule.Queries) *Handler {
	return &Handler{commands: commands, queries: queries}
}

// Register mounts the routes on an authenticated router (e.g. /api/v1).
func (h *Handler) Register(r fiber.Router, guard httpx.Guard) {
	r.Get("/rooms/:id/schedules", guard(permission.RoomRead), h.list)
	r.Post("/rooms/:id/schedules", guard(permission.MessageSend), h.create)
	r.Delete("/rooms/:id/schedules/:schedule", guard(permission.MessageSend), h.delete)
}

// Schedule is the wire representation.
type Schedule struct {
	ID       string    `json:"id"`
	Body     string    `json:"body"`
	Timezone string    `json:"timezone"`
	Time     string    `json:"time"`          // 09:30, in the timezone
	Day      string    `json:"day,omitempty"` // 2026-01-31, when it is sent once
	Weekdays []int     `json:"weekdays"`      // 0 is Sunday; empty when it is sent once
	NextAt   time.Time `json:"next_at"`
	Stopped  bool      `json:"stopped"` // its author could not write there when its time came
}

// CreateRequest is the body of POST /rooms/:id/schedules. It has either a day
// or weekdays.
type CreateRequest struct {
	Body     string `json:"body"`
	Timezone string `json:"timezone"`
	Time     string `json:"time"`
	Day      string `json:"day"`
	Weekdays []int  `json:"weekdays"`
}

func toWire(s schedule.Schedule) Schedule {
	out := Schedule{
		ID: s.ID.String(), Body: s.Body, Timezone: s.When.Zone, Time: s.When.Clock, Day: s.When.Day, Weekdays: []int{},
		NextAt: s.NextAt, Stopped: s.StoppedAt != nil,
	}
	for _, d := range s.When.Days {
		out.Weekdays = append(out.Weekdays, int(d))
	}
	return out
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
	out := query.Paginated[Schedule]{Items: make([]Schedule, len(found.Items)), Page: found.Page}
	for i, s := range found.Items {
		out.Items[i] = toWire(s)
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
	input := schedule.Create{Body: body.Body, When: schedule.When{Zone: body.Timezone, Clock: body.Time, Day: body.Day}}
	for _, d := range body.Weekdays {
		input.When.Days = append(input.When.Days, time.Weekday(d))
	}
	s, err := h.commands.Create(c.Context(), p.Tenant, p.User, in, input)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(toWire(s))
}

func (h *Handler) delete(c fiber.Ctx) error {
	p, in, err := target(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseScheduleID(c.Params("schedule"))
	if err != nil {
		return errx.NotFound("scheduled message not found")
	}
	if err := h.commands.Delete(c.Context(), p.Tenant, p.User, in, id); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}
