package roomhttp

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/gofiber/fiber/v3"
)

func (h *Handler) registerInvitations(r fiber.Router, guard httpx.Guard) {
	r.Get("/rooms/:id/invitations", guard(permission.RoomWrite), h.invitations)
	r.Post("/rooms/:id/invitations/link", guard(permission.RoomWrite), h.inviteByLink)
	r.Post("/rooms/:id/invitations/email", guard(permission.PeopleInvite), h.inviteByEmail)
	r.Post("/rooms/:id/invitations/:invitation/renew", guard(permission.PeopleInvite), h.renewInvitation)
	r.Delete("/rooms/:id/invitations/:invitation", guard(permission.RoomWrite), h.revokeInvitation)
	r.Post("/invitations/redeem", guard(permission.RoomRead), h.redeem)

	r.Put("/admin/rooms/:id/default", guard(permission.AdminAccess), h.setDefault)
	r.Get("/admin/rooms/ownerless", guard(permission.RoomAdmin), h.ownerless)
	r.Post("/admin/rooms/:id/transfer", guard(permission.RoomAdmin), h.transferOwnerless)
	r.Delete("/admin/rooms/:id", guard(permission.RoomAdmin), h.deleteOwnerless)
}

// Invitation is the wire representation of an open invitation.
type Invitation struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Role      string    `json:"role"`
	Email     string    `json:"email,omitempty"`
	Guest     bool      `json:"guest,omitempty"` // they come to the team as a guest
	MaxUses   int       `json:"max_uses"`        // zero is unlimited
	Uses      int       `json:"uses"`
	InvitedBy string    `json:"invited_by"` // handle
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// IssuedInvitation is an invitation just made, with its token when it is known.
// It is not shown again.
type IssuedInvitation struct {
	Invitation
	Token    string        `json:"token,omitempty"`
	Delivery team.Delivery `json:"delivery,omitempty"`
}

// InviteByLinkRequest is the body of POST /rooms/:id/invitations/link.
type InviteByLinkRequest struct {
	Role    room.Role `json:"role"`
	Days    int       `json:"days"`
	MaxUses int       `json:"max_uses"`
}

// InviteByEmailRequest is the body of POST /rooms/:id/invitations/email.
type InviteByEmailRequest struct {
	Email string    `json:"email"`
	Role  room.Role `json:"role"`
	Guest bool      `json:"guest"`
}

// RedeemRequest is the body of POST /invitations/redeem.
type RedeemRequest struct {
	Token string `json:"token"`
}

// OwnerlessRoom is the wire representation of a room whose owner left the team.
type OwnerlessRoom struct {
	ID         string    `json:"id"`
	Slug       string    `json:"slug"`
	Name       string    `json:"name"`
	Visibility string    `json:"visibility"`
	Owner      Member    `json:"owner"`
	People     []Member  `json:"people"` // who can own it
	CreatedAt  time.Time `json:"created_at"`
}

func invitationToWire(i room.InvitationView) Invitation {
	return Invitation{
		ID: i.ID.String(), Kind: string(i.Kind), Role: string(i.Role), Email: i.Email, Guest: i.Guest, MaxUses: i.MaxUses, Uses: i.Uses,
		InvitedBy: i.Inviter.Handle, CreatedAt: i.CreatedAt, ExpiresAt: i.ExpiresAt,
	}
}

func ownerlessToWire(o room.Ownerless) OwnerlessRoom {
	out := OwnerlessRoom{
		ID: o.ID.String(), Slug: o.Slug, Name: o.Name, Visibility: string(o.Visibility),
		Owner: memberToWire(o.Owner), People: make([]Member, 0, len(o.People)), CreatedAt: o.CreatedAt,
	}
	for _, p := range o.People {
		out.People = append(out.People, memberToWire(p))
	}
	return out
}

func (h *Handler) invitations(c fiber.Ctx) error {
	p, id, err := target(c)
	if err != nil {
		return err
	}
	page, err := httpx.ParsePagination(c)
	if err != nil {
		return err
	}
	res, err := h.queries.Invitations(c.Context(), p.Tenant, p.User, id, page)
	if err != nil {
		return err
	}
	return c.JSON(pageToWire(res, invitationToWire))
}

func invited(c fiber.Ctx, i room.IssuedInvitation, err error) error {
	if err != nil {
		return err
	}
	httpx.SetLocation(c, "/rooms/"+i.Room.String()+"/invitations/"+i.ID.String())
	return issued(c.Status(fiber.StatusCreated), i)
}

func issued(c fiber.Ctx, i room.IssuedInvitation) error {
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(IssuedInvitation{Invitation: invitationToWire(i.InvitationView), Token: i.Token, Delivery: i.Delivery})
}

func (h *Handler) inviteByLink(c fiber.Ctx) error {
	p, id, err := target(c)
	if err != nil {
		return err
	}
	var body InviteByLinkRequest
	if err := bind(c, &body); err != nil {
		return err
	}
	i, err := h.commands.InviteByLink(c.Context(), p.Tenant, p.User, id, room.InviteByLink(body))
	return invited(c, i, err)
}

func (h *Handler) inviteByEmail(c fiber.Ctx) error {
	p, id, err := target(c)
	if err != nil {
		return err
	}
	var body InviteByEmailRequest
	if err := bind(c, &body); err != nil {
		return err
	}
	i, err := h.commands.InviteByEmail(c.Context(), p.Tenant, p.User, id, room.InviteByEmail(body))
	return invited(c, i, err)
}

func invitationOf(c fiber.Ctx) (identity.Principal, identity.RoomID, identity.InvitationID, error) {
	p, id, err := target(c)
	if err != nil {
		return p, id, identity.InvitationID{}, err
	}
	invitation, err := identity.ParseInvitationID(c.Params("invitation"))
	if err != nil {
		err = errx.NotFound("invitation not found")
	}
	return p, id, invitation, err
}

func (h *Handler) renewInvitation(c fiber.Ctx) error {
	p, id, invitation, err := invitationOf(c)
	if err != nil {
		return err
	}
	i, err := h.commands.RenewInvitation(c.Context(), p.Tenant, p.User, id, invitation)
	if err != nil {
		return err
	}
	return issued(c, i)
}

func (h *Handler) revokeInvitation(c fiber.Ctx) error {
	p, id, invitation, err := invitationOf(c)
	if err != nil {
		return err
	}
	if err := h.commands.RevokeInvitation(c.Context(), p.Tenant, p.User, id, invitation); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *Handler) redeem(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	var body RedeemRequest
	if err := bind(c, &body); err != nil {
		return err
	}
	v, err := h.commands.Redeem(c.Context(), p.Tenant, p.User, body.Token)
	if err != nil {
		return err
	}
	return c.JSON(toWire(v))
}

func (h *Handler) ownerless(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	rooms, err := h.queries.Ownerless(c.Context(), p.Tenant, p.User)
	if err != nil {
		return err
	}
	out := make([]OwnerlessRoom, 0, len(rooms))
	for _, r := range rooms {
		out = append(out, ownerlessToWire(r))
	}
	return c.JSON(fiber.Map{"items": out})
}

func (h *Handler) transferOwnerless(c fiber.Ctx) error {
	p, id, err := target(c)
	if err != nil {
		return err
	}
	var body TransferRequest
	if err := bind(c, &body); err != nil {
		return err
	}
	if err := h.commands.TransferOwnerless(c.Context(), p.Tenant, p.User, id, body.MemberID); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *Handler) deleteOwnerless(c fiber.Ctx) error {
	p, id, err := target(c)
	if err != nil {
		return err
	}
	if err := h.commands.DeleteOwnerless(c.Context(), p.Tenant, p.User, id); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// DefaultRequest is the body of PUT /admin/rooms/:id/default.
type DefaultRequest struct {
	Default bool `json:"default"`
}

func (h *Handler) setDefault(c fiber.Ctx) error {
	p, id, err := target(c)
	if err != nil {
		return err
	}
	var body DefaultRequest
	if err := c.Bind().JSON(&body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	if err := h.commands.SetDefault(c.Context(), p.Tenant, p.User, id, body.Default); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}
