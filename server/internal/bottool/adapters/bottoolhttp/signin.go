package bottoolhttp

import (
	"encoding/json"
	"net/url"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/gofiber/fiber/v3"
)

// Callback is where people come back to after signing in to a tool. Services
// know it, so it never changes.
const Callback = "/auth/tools/callback"

const (
	attemptCookie = "ahoy_tool"
	attemptPath   = "/auth/tools"
	// maxCookie is what every browser keeps.
	maxCookie = 3800
)

// AppRequest is the body of PUT /admin/tools/:tool/app.
type AppRequest struct {
	ID     string `json:"id"`
	Secret string `json:"secret"`
}

// SignInResponse says where the browser has to go.
type SignInResponse struct {
	URL string `json:"url"`
}

// carried is what the browser takes along, sealed.
type carried struct {
	Attempt bottool.Attempt `json:"a"`
	Back    string          `json:"b"` // the page it left
}

// RegisterPublic mounts the way back from a service. It has no session to show
// there: who it is comes in the cookie.
func (h *Handler) RegisterPublic(r fiber.Router) {
	r.Get("/tools/callback", h.back)
}

func (h *Handler) register(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseBotToolID(c.Params("tool"))
	if err != nil {
		return bottool.NotFound()
	}
	var in AppRequest
	if err := body(c, &in); err != nil {
		return err
	}
	if err := h.commands.Register(c.Context(), p.Tenant, p.User, id, bottool.App{ID: in.ID, Secret: in.Secret}); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *Handler) signIn(c fiber.Ctx) error {
	p, ws, err := bot(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseBotToolID(c.Params("tool"))
	if err != nil {
		return bottool.NotFound()
	}
	var in SignInRequest
	if len(c.Body()) > 0 {
		if err := body(c, &in); err != nil {
			return err
		}
	}
	attempt, page, err := h.commands.SignIn(c.Context(), p.Tenant, p.User, ws, id, bottool.Mode(in.Mode))
	if err != nil {
		return err
	}
	back := "/agents/" + ws.String() + "/settings"
	if team := httpx.TeamOf(c); team != "" {
		back = "/s/" + url.PathEscape(team) + back
	}
	raw, err := json.Marshal(carried{Attempt: attempt, Back: back})
	if err != nil {
		return errx.Wrap(err, "encode the sign-in to a tool", errx.TypeInternal)
	}
	sealed, err := h.opts.Box.SealString(raw)
	if err != nil {
		return errx.Wrap(err, "seal the sign-in to a tool", errx.TypeInternal)
	}
	if len(sealed) > maxCookie {
		return errx.External("the service gave Ahoy a name that is too long")
	}
	h.carry(c, sealed, time.Until(attempt.EndsAt))
	return c.JSON(SignInResponse{URL: page})
}

func (h *Handler) carry(c fiber.Ctx, value string, lasts time.Duration) {
	c.Cookie(&fiber.Cookie{
		Name: attemptCookie, Value: value, Path: attemptPath, MaxAge: int(lasts.Seconds()),
		HTTPOnly: true, Secure: h.opts.Secure, SameSite: fiber.CookieSameSiteLaxMode,
	})
}

// back finishes a sign-in and returns to the page of the bot, which says how it
// went. What the service says of itself is not repeated there.
func (h *Handler) back(c fiber.Ctx) error {
	c.Set(fiber.HeaderCacheControl, "no-store")
	c.Set(fiber.HeaderReferrerPolicy, "no-referrer")
	raw, err := h.opts.Box.OpenString(c.Cookies(attemptCookie))
	var in carried
	if err != nil || json.Unmarshal(raw, &in) != nil || in.Attempt.State == "" {
		return c.Status(fiber.StatusBadRequest).SendString("This sign-in has expired, or began in another browser. Go back to Ahoy and try again.")
	}
	h.carry(c, "", -time.Second)
	how := "ok"
	if refused := c.Query("error"); refused != "" {
		h.opts.Log.Warn("a tool refused a sign-in", "tool", in.Attempt.Tool, "error", refused)
		how = "failed"
		if refused == "access_denied" {
			how = "denied"
		}
	} else if err := h.commands.Finish(c.Context(), in.Attempt, bottool.Return{State: c.Query("state"), Code: c.Query("code"), Issuer: c.Query("iss")}); err != nil {
		h.opts.Log.Warn("a sign-in to a tool did not finish", "tool", in.Attempt.Tool, "err", err)
		how = "failed"
	}
	q := url.Values{"tool": {in.Attempt.Tool.String()}, "sign_in": {how}}
	return c.Redirect().Status(fiber.StatusSeeOther).To(h.opts.PublicURL + in.Back + "?" + q.Encode())
}
