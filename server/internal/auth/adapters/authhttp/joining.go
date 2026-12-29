package authhttp

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/gofiber/fiber/v3"
)

// JoinRequest is the body of POST /api/v1/account/join.
type JoinRequest struct {
	Token string `json:"token"` // of a link
}

// ReceivedInvitation is an item of GET /api/v1/account/invitations.
type ReceivedInvitation struct {
	ID        string    `json:"id"`
	Team      string    `json:"team"`
	Logo      string    `json:"logo,omitempty"` // a data URL
	Inviter   string    `json:"inviter,omitempty"`
	ExpiresAt time.Time `json:"expires_at"`
}

// AnswerRequest is the body of POST /api/v1/account/invitations/:id.
type AnswerRequest struct {
	Accept bool `json:"accept"`
}

func visitorOf(p identity.Principal) team.Visitor {
	return team.Visitor{User: p.User, Name: p.Name, Email: p.Email}
}

func (h *Handler) join(c fiber.Ctx) error {
	p, err := h.caller(c)
	if err != nil {
		return err
	}
	var body JoinRequest
	if err := c.Bind().JSON(&body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	t, err := h.joining.JoinByLink(c.Context(), visitorOf(p), body.Token)
	if err != nil {
		return err
	}
	return c.JSON(tenantOf(t))
}

func (h *Handler) received(logo team.Logo) fiber.Handler {
	return func(c fiber.Ctx) error {
		p, err := h.caller(c)
		if err != nil {
			return err
		}
		found, err := h.joining.Received(c.Context(), visitorOf(p))
		if err != nil {
			return err
		}
		items := make([]ReceivedInvitation, len(found))
		for i, x := range found {
			items[i] = ReceivedInvitation{ID: x.ID.String(), Team: x.Team.Name, Inviter: x.Inviter, ExpiresAt: x.ExpiresAt}
			if logo == nil {
				continue
			}
			if items[i].Logo, err = logo(c.Context(), x.Team.Tenant); err != nil {
				return err
			}
		}
		return c.JSON(fiber.Map{"items": items})
	}
}

func (h *Handler) answer(c fiber.Ctx) error {
	p, err := h.caller(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseInvitationID(c.Params("id"))
	if err != nil {
		return team.ErrInvalidInvitation()
	}
	var body AnswerRequest
	if err := c.Bind().JSON(&body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	t, err := h.joining.Answer(c.Context(), visitorOf(p), id, body.Accept)
	if err != nil {
		return err
	}
	return c.JSON(tenantOf(t))
}
