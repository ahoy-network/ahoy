// Package teamhttp serves whoever was invited to the team and has no session.
package teamhttp

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/gofiber/fiber/v3"
)

// Handler serves the invitation to the team.
type Handler struct{ onboarding team.Onboarding }

// New builds the handler.
func New(o team.Onboarding) *Handler { return &Handler{onboarding: o} }

// RegisterPublic mounts the routes. The token travels in the body, never in the
// URL, which ends up in logs.
func (h *Handler) RegisterPublic(r fiber.Router) {
	r.Post("/invitation/preview", h.preview)
	r.Post("/invitation/accept", h.accept)
}

// PreviewRequest is the body of POST /invitation/preview.
type PreviewRequest struct {
	Token string `json:"token"`
}

// Preview is the wire representation of an invitation to the team.
type Preview struct {
	Team             string    `json:"team"`
	Email            string    `json:"email"` // masked
	ExpiresAt        time.Time `json:"expires_at"`
	PasswordRequired bool      `json:"password_required"`
}

// AcceptRequest is the body of POST /invitation/accept.
type AcceptRequest struct {
	Token    string `json:"token"`
	Name     string `json:"name"`
	Password string `json:"password"`
}

func bind(c fiber.Ctx, body any) error {
	if err := c.Bind().JSON(body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	return nil
}

func (h *Handler) preview(c fiber.Ctx) error {
	var body PreviewRequest
	if err := bind(c, &body); err != nil {
		return err
	}
	if body.Token == "" {
		return team.ErrInvalidInvitation()
	}
	p, err := h.onboarding.Preview(c.Context(), body.Token)
	if err != nil {
		return err
	}
	return c.JSON(Preview(p))
}

func (h *Handler) accept(c fiber.Ctx) error {
	var body AcceptRequest
	if err := bind(c, &body); err != nil {
		return err
	}
	if err := h.onboarding.Accept(c.Context(), team.Acceptance(body)); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}
