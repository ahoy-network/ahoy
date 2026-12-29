package teamhttp

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/gofiber/fiber/v3"
)

func (h *Handler) registerInvitations(r fiber.Router, guard httpx.Guard) {
	r.Get("/team/door", guard(permission.TeamRead), h.door)
	r.Put("/team/door", guard(permission.AdminAccess), h.setDoor)
	r.Get("/team/invitations", guard(permission.TeamRead), h.invitations)
	r.Post("/team/invitations/email", guard(permission.RoomWrite), h.inviteByEmail)
	r.Post("/team/invitations/link", guard(permission.RoomWrite), h.inviteByLink)
	r.Post("/team/invitations/:id/decision", guard(permission.AdminAccess), h.decide)
	r.Post("/team/invitations/:id/renew", guard(permission.RoomWrite), h.renew)
	r.Delete("/team/invitations/:id", guard(permission.RoomWrite), h.withdraw)
}

// Door is the wire representation of how people get into the team, and the body
// of PUT /team/door.
type Door struct {
	Policy string `json:"policy"` // everyone, approval or admins
	Paused bool   `json:"paused"`
}

// Invitation is the wire representation of an invitation to the team.
type Invitation struct {
	ID        string     `json:"id"`
	Kind      string     `json:"kind"`
	State     string     `json:"state"`
	Email     string     `json:"email,omitempty"`
	Role      string     `json:"role"`
	Rooms     []string   `json:"rooms"`
	Note      string     `json:"note,omitempty"`
	MaxUses   int        `json:"max_uses"`
	Uses      int        `json:"uses"`
	InvitedBy string     `json:"invited_by"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"` // a proposal has none
}

// Issued is an invitation just made, with what is not told again.
type Issued struct {
	Invitation
	Token    string `json:"token,omitempty"`
	Delivery string `json:"delivery,omitempty"` // of an email
}

// EmailRequest is the body of POST /team/invitations/email.
type EmailRequest struct {
	Email string            `json:"email"`
	Role  string            `json:"role"`
	Rooms []identity.RoomID `json:"rooms"`
	Note  string            `json:"note"`
}

// LinkRequest is the body of POST /team/invitations/link.
type LinkRequest struct {
	Days    int               `json:"days"`
	MaxUses int               `json:"max_uses"`
	Rooms   []identity.RoomID `json:"rooms"`
}

// DecisionRequest is the body of POST /team/invitations/:id/decision.
type DecisionRequest struct {
	Approve bool `json:"approve"`
}

func invitationOf(i team.Invitation) Invitation {
	out := Invitation{
		ID: i.ID.String(), Kind: string(i.Kind), State: string(i.State), Email: i.Email, Role: i.Role, Rooms: identity.Strings(i.Rooms),
		Note: i.Note, MaxUses: i.MaxUses, Uses: i.Uses, InvitedBy: i.InvitedBy.String(), CreatedAt: i.CreatedAt,
	}
	if !i.ExpiresAt.IsZero() {
		out.ExpiresAt = &i.ExpiresAt
	}
	return out
}

func issuedOf(i team.IssuedInvitation) Issued {
	return Issued{Invitation: invitationOf(i.Invitation), Token: i.Token, Delivery: string(i.Delivery)}
}

func (h *Handler) door(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	d, err := h.inviting.Door(c.Context(), p.Tenant)
	if err != nil {
		return err
	}
	return c.JSON(Door{Policy: string(d.Policy), Paused: d.Paused})
}

func (h *Handler) setDoor(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	var body Door
	if err := bind(c, &body); err != nil {
		return err
	}
	door := team.Door{Policy: team.InvitePolicy(body.Policy), Paused: body.Paused}
	if err := h.inviting.SetDoor(c.Context(), p.Tenant, p.User, door); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *Handler) invitations(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	found, err := h.inviting.Pending(c.Context(), p.Tenant, p.User)
	if err != nil {
		return err
	}
	items := make([]Invitation, len(found))
	for i, x := range found {
		items[i] = invitationOf(x)
	}
	return c.JSON(fiber.Map{"items": items})
}

func (h *Handler) inviteByEmail(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	var body EmailRequest
	if err := bind(c, &body); err != nil {
		return err
	}
	made, err := h.inviting.InviteByEmail(c.Context(), p.Tenant, p.User, team.InviteByEmail(body))
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(issuedOf(made))
}

func (h *Handler) inviteByLink(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	var body LinkRequest
	if err := bind(c, &body); err != nil {
		return err
	}
	made, err := h.inviting.InviteByLink(c.Context(), p.Tenant, p.User, team.InviteByLink(body))
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(issuedOf(made))
}

// one returns the caller and the invitation of the route.
func one(c fiber.Ctx) (identity.Principal, identity.InvitationID, error) {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return p, identity.InvitationID{}, err
	}
	id, err := identity.ParseInvitationID(c.Params("id"))
	if err != nil {
		return p, id, errx.NotFound("invitation not found")
	}
	return p, id, nil
}

func (h *Handler) decide(c fiber.Ctx) error {
	p, id, err := one(c)
	if err != nil {
		return err
	}
	var body DecisionRequest
	if err := bind(c, &body); err != nil {
		return err
	}
	decided, err := h.inviting.Decide(c.Context(), p.Tenant, p.User, id, body.Approve)
	if err != nil {
		return err
	}
	return c.JSON(issuedOf(decided))
}

func (h *Handler) renew(c fiber.Ctx) error {
	p, id, err := one(c)
	if err != nil {
		return err
	}
	renewed, err := h.inviting.Renew(c.Context(), p.Tenant, p.User, id)
	if err != nil {
		return err
	}
	return c.JSON(issuedOf(renewed))
}

func (h *Handler) withdraw(c fiber.Ctx) error {
	p, id, err := one(c)
	if err != nil {
		return err
	}
	if err := h.inviting.Withdraw(c.Context(), p.Tenant, p.User, id); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// LinkPreview is what whoever holds a link sees before joining.
type LinkPreview struct {
	Team      string    `json:"team"`
	Slug      string    `json:"slug"`
	Logo      string    `json:"logo,omitempty"` // a data URL
	Inviter   string    `json:"inviter,omitempty"`
	ExpiresAt time.Time `json:"expires_at"`
	SignUp    bool      `json:"sign_up"` // someone without an account can make one
}

// SignUpRequest is the body of POST /invitation/link/signup.
type SignUpRequest struct {
	Token string `json:"token"`
	Email string `json:"email"`
}

func (h *Handler) previewLink(c fiber.Ctx) error {
	var body PreviewRequest
	if err := bind(c, &body); err != nil {
		return err
	}
	if body.Token == "" {
		return team.ErrInvalidInvitation()
	}
	p, err := h.joining.PreviewLink(c.Context(), body.Token)
	if err != nil {
		return err
	}
	logo, err := h.logoOf(c, p.Team.Tenant)
	if err != nil {
		return err
	}
	return c.JSON(LinkPreview{
		Team: p.Team.Name, Slug: p.Team.Slug, Logo: logo, Inviter: p.Inviter, ExpiresAt: p.ExpiresAt, SignUp: p.SignUp,
	})
}

func (h *Handler) signUp(c fiber.Ctx) error {
	var body SignUpRequest
	if err := bind(c, &body); err != nil {
		return err
	}
	if err := h.joining.SignUpByLink(c.Context(), team.LinkSignup(body)); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *Handler) logoOf(c fiber.Ctx, tenant identity.TenantID) (string, error) {
	if h.logo == nil {
		return "", nil
	}
	return h.logo(c.Context(), tenant)
}
