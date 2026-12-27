package contextdochttp

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/gofiber/fiber/v3"
)

// Proposal is the wire representation of a text an agent wants a section to
// have.
type Proposal struct {
	ID          string             `json:"id"`
	Section     contextdoc.Section `json:"section"`
	BaseVersion int64              `json:"base_version"` // the one it was written from
	Body        string             `json:"body"`
	Author      Author             `json:"author"`
	CreatedAt   time.Time          `json:"created_at"`
}

// ApproveRequest is the body of
// POST /rooms/:id/context/proposals/:proposal/approve.
type ApproveRequest struct {
	BaseVersion int64 `json:"base_version"` // the one the person compared it with
}

// Room is the wire representation of where a proposal waits.
type Room struct {
	ID   string `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
}

// Waiting is the wire representation of a proposal that waits for the caller.
type Waiting struct {
	Proposal
	Room Room `json:"room"`
}

func proposalOfView(p contextdoc.ProposalView) Proposal {
	return Proposal{
		ID: p.ID.String(), Section: p.Section, BaseVersion: p.Base, Body: p.Body, Author: authorOf(p.Author, p.By), CreatedAt: p.CreatedAt,
	}
}

func (h *Handler) waiting(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	page, err := httpx.ParsePagination(c)
	if err != nil {
		return err
	}
	found, err := h.queries.Waiting(c.Context(), p.Tenant, p.User, page)
	if err != nil {
		return err
	}
	out := query.Paginated[Waiting]{Items: make([]Waiting, len(found.Items)), Page: found.Page}
	for i, w := range found.Items {
		out.Items[i] = Waiting{Proposal: proposalOfView(w.ProposalView), Room: Room{ID: w.Room.ID.String(), Slug: w.Room.Slug, Name: w.Room.Name}}
	}
	return c.JSON(out)
}

func (h *Handler) proposals(c fiber.Ctx) error {
	at, err := document(ofRoom).target(c)
	if err != nil {
		return err
	}
	page, err := httpx.ParsePagination(c)
	if err != nil {
		return err
	}
	found, err := h.queries.Proposals(c.Context(), at.doc, at.who, contextdoc.ProposalFilter{}, page)
	if err != nil {
		return err
	}
	out := query.Paginated[Proposal]{Items: make([]Proposal, len(found.Items)), Page: found.Page}
	for i, p := range found.Items {
		out.Items[i] = proposalOfView(p)
	}
	return c.JSON(out)
}

func proposalOf(c fiber.Ctx) (target, identity.ContextProposalID, error) {
	at, err := document(ofRoom).target(c)
	if err != nil {
		return at, identity.ContextProposalID{}, err
	}
	id, err := identity.ParseContextProposalID(c.Params("proposal"))
	if err != nil {
		return at, id, errx.NotFound("proposal not found")
	}
	return at, id, nil
}

func (h *Handler) approve(c fiber.Ctx) error {
	at, id, err := proposalOf(c)
	if err != nil {
		return err
	}
	var body ApproveRequest
	if err := bind(c, &body); err != nil {
		return err
	}
	v, err := h.commands.Approve(c.Context(), at.doc, at.who, id, contextdoc.Approve{Base: body.BaseVersion})
	if err != nil {
		return err
	}
	return c.JSON(toWire(v))
}

func (h *Handler) reject(c fiber.Ctx) error {
	at, id, err := proposalOf(c)
	if err != nil {
		return err
	}
	if err := h.commands.Reject(c.Context(), at.doc, at.who, id); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}
