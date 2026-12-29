// Package teamhttp serves a team to the people in it, and to whoever was invited
// to it and has no session.
package teamhttp

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/gofiber/fiber/v3"
)

// Handler serves /team and the invitation to it.
type Handler struct {
	commands   team.Commands
	places     team.Places
	onboarding team.Onboarding
	inviting   team.Inviting
	joining    team.Joining
	logo       team.Logo
}

// New builds the handler.
func New(c team.Commands, p team.Places, o team.Onboarding, i team.Inviting, j team.Joining) *Handler {
	return &Handler{commands: c, places: p, onboarding: o, inviting: i, joining: j}
}

// WithLogo gives the handler the logos of the teams that people are invited to.
func (h *Handler) WithLogo(logo team.Logo) *Handler { h.logo = logo; return h }

// RegisterPublic mounts the routes. The token travels in the body, never in the
// URL, which ends up in logs.
func (h *Handler) RegisterPublic(r fiber.Router) {
	r.Post("/invitation/preview", h.preview)
	r.Post("/invitation/accept", h.accept)
	r.Post("/invitation/link/preview", h.previewLink)
	r.Post("/invitation/link/signup", h.signUp)
}

// PreviewRequest is the body of POST /invitation/preview.
type PreviewRequest struct {
	Token string `json:"token"`
}

// Preview is the wire representation of an invitation to the team.
type Preview struct {
	Team             string    `json:"team"`
	Slug             string    `json:"slug"`
	Logo             string    `json:"logo,omitempty"` // a data URL
	Inviter          string    `json:"inviter,omitempty"`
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
	logo, err := h.logoOf(c, p.Tenant)
	if err != nil {
		return err
	}
	return c.JSON(Preview{
		Team: p.Team, Slug: p.Slug, Logo: logo, Inviter: p.Inviter, Email: p.Email, ExpiresAt: p.ExpiresAt, PasswordRequired: p.PasswordRequired,
	})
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
