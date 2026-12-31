// Package botpagehttp lets the person in charge of a bot open its pages, and who
// is in a channel its panels.
package botpagehttp

import (
	"strconv"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/botpage"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/panel"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/gofiber/fiber/v3"
)

// Handler serves the pages of a workspace.
type Handler struct{ commands botpage.Commands }

// New builds the handler.
func New(commands botpage.Commands) *Handler { return &Handler{commands: commands} }

// Register mounts the routes on an authenticated router (e.g. /api/v1).
func (h *Handler) Register(r fiber.Router, guard httpx.Guard) {
	r.Post("/workspaces/:id/pages/:page/:place/open", guard(permission.WorkspaceRead), h.open)
	r.Post("/admin/connectors/:id/pages/:page/:place/open", guard(permission.AdminAccess), h.open)
	r.Post("/rooms/:id/panels/:source/:page/open", guard(permission.RoomRead), h.show)
}

// Panel is one for the person who asked. The web gives the panel its token and
// who looks at it, and asks again before the token ends.
type Panel struct {
	Address   string       `json:"address"`
	Token     string       `json:"token"`
	ExpiresIn int          `json:"expires_in"` // seconds
	Viewer    botpage.Card `json:"viewer"`
}

func (h *Handler) show(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	in, err := identity.ParseRoomID(c.Params("id"))
	if err != nil {
		return err
	}
	source, err := identity.ParseNoticeSourceID(c.Params("source"))
	if err != nil {
		return panel.NotFound()
	}
	seen, err := h.commands.Show(c.Context(), p.Tenant, p.User, in, panel.Ref{Source: source, Page: c.Params("page")})
	if err != nil {
		return err
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(Panel{Address: seen.Address, Token: seen.Token, ExpiresIn: int(botpage.ViewLasts.Seconds()), Viewer: botpage.CardOf(seen.Viewer)})
}

// Opened says where to send the pass, in a form.
type Opened struct {
	Address string `json:"address"`
	Pass    string `json:"pass"`
}

func (h *Handler) open(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseProgramID(c.Params("id"))
	if err != nil {
		return err
	}
	place, err := strconv.Atoi(c.Params("place"))
	if err != nil {
		return botpage.NotFound()
	}
	address, pass, err := h.commands.Open(c.Context(), p.Tenant, p.User, botpack.PlacePage{Program: id, Page: c.Params("page"), Place: place})
	if err != nil {
		return err
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(Opened{Address: address + botpage.EnterPath, Pass: pass})
}
