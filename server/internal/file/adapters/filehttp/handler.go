// Package filehttp exposes over Fiber how people upload files and what the team
// allows. Reading one belongs to the message it is in.
package filehttp

import (
	"strconv"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/gofiber/fiber/v3"
)

// Handler serves /files. It depends only on the Commands/Queries ports.
type Handler struct {
	commands file.Commands
	queries  file.Queries
}

// New builds the handler.
func New(commands file.Commands, queries file.Queries) *Handler {
	return &Handler{commands: commands, queries: queries}
}

// Register mounts the routes on an authenticated router (e.g. /api/v1).
func (h *Handler) Register(r fiber.Router, guard httpx.Guard) {
	r.Get("/files/policy", guard(permission.RoomRead), h.policy)
	r.Put("/files/policy", guard(permission.AdminAccess), h.setPolicy)
	r.Get("/files/space", guard(permission.AdminAccess), h.space)
	r.Post("/files", guard(permission.MessageSend), h.start)
	r.Put("/files/:id/content", guard(permission.MessageSend), h.append)
	r.Delete("/files/:id", guard(permission.MessageSend), h.cancel)
}

// Policy is the wire representation of what the team allows.
type Policy struct {
	People     bool   `json:"people"`
	Agents     string `json:"agents"`      // free, ask or none
	MaxBytes   int64  `json:"max_bytes"`   // of one file
	SpaceBytes int64  `json:"space_bytes"` // of all of them
}

func policyToWire(p file.Policy) Policy {
	return Policy{People: p.People, Agents: string(p.Agents), MaxBytes: p.MaxBytes, SpaceBytes: p.SpaceBytes}
}

// Space is how much the files of the team take.
type Space struct {
	UsedBytes int64 `json:"used_bytes"`
}

// UploadRequest is the body of POST /files.
type UploadRequest struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// Upload is a file on its way.
type Upload struct {
	ID        string `json:"id"`
	Received  int64  `json:"received"`
	Ready     bool   `json:"ready"`
	PartBytes int    `json:"part_bytes"` // the most to send at once
}

func uploadToWire(f file.File) Upload {
	return Upload{ID: f.ID.String(), Received: f.Received, Ready: f.Ready(), PartBytes: file.PartBytes}
}

func (h *Handler) policy(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	policy, err := h.queries.Policy(c.Context(), p.Tenant)
	if err != nil {
		return err
	}
	return c.JSON(policyToWire(policy))
}

func (h *Handler) setPolicy(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	var body Policy
	if err := c.Bind().JSON(&body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	saved, err := h.commands.SetPolicy(c.Context(), p.Tenant, p.User,
		file.Policy{People: body.People, Agents: file.AgentRule(body.Agents), MaxBytes: body.MaxBytes, SpaceBytes: body.SpaceBytes})
	if err != nil {
		return err
	}
	return c.JSON(policyToWire(saved))
}

func (h *Handler) space(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	used, err := h.queries.Used(c.Context(), p.Tenant)
	if err != nil {
		return err
	}
	return c.JSON(Space{UsedBytes: used})
}

func (h *Handler) start(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	var body UploadRequest
	if err := c.Bind().JSON(&body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	f, err := h.commands.Start(c.Context(), p.Tenant, file.By{User: p.User}, file.Upload(body))
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(uploadToWire(f))
}

func (h *Handler) append(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseFileID(c.Params("id"))
	if err != nil {
		return file.NotFound()
	}
	offset, err := strconv.ParseInt(c.Query("offset"), 10, 64)
	if err != nil {
		return errx.Validation("offset must say where the part goes")
	}
	f, err := h.commands.Append(c.Context(), p.Tenant, file.By{User: p.User}, id, file.Part{Offset: offset, Data: c.Body()})
	if err != nil {
		return err
	}
	return c.JSON(uploadToWire(f))
}

func (h *Handler) cancel(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseFileID(c.Params("id"))
	if err != nil {
		return file.NotFound()
	}
	if err := h.commands.Cancel(c.Context(), p.Tenant, file.By{User: p.User}, id); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}
