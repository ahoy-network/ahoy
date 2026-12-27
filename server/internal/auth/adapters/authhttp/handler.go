// Package authhttp exposes sign-in over Fiber: the BFF login flow
// (/auth/login, /auth/callback, /auth/logout), the authentication middleware
// (session cookie or bearer token), the permission Guard and /api/v1/me.
package authhttp

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/auth"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/platform"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
	"github.com/gofiber/fiber/v3"
)

// Cookie names.
const (
	SessionCookie = "ahoy_session"
	LoginCookie   = "ahoy_login"
)

const loginTTL = 10 * time.Minute

// Options configure the handler.
type Options struct {
	PublicURL      string   // the app origin; OAuth callbacks and redirects land here
	AllowedOrigins []string // origins trusted for state-changing cookie requests
	CookieSecure   bool
	Edition        string
}

// Handler serves the auth routes and middleware.
type Handler struct {
	commands   auth.Commands
	queries    auth.Queries
	authorizer auth.Authorizer
	tenants    platform.TenantResolver
	box        *secretbox.Box
	opts       Options
	log        *slog.Logger
}

// New builds the handler.
func New(c auth.Commands, q auth.Queries, a auth.Authorizer, tenants platform.TenantResolver, box *secretbox.Box, opts Options, log *slog.Logger) *Handler {
	return &Handler{commands: c, queries: q, authorizer: a, tenants: tenants, box: box, opts: opts, log: log}
}

// RegisterAuth mounts the unauthenticated /auth routes on app.
func (h *Handler) RegisterAuth(r fiber.Router) {
	r.Get("/auth/login", h.login)
	r.Get("/auth/callback", h.callback)
	r.Post("/auth/logout", h.logout)
}

// RegisterAPI mounts authenticated routes on r (already behind Authenticate).
func (h *Handler) RegisterAPI(r fiber.Router) {
	r.Get("/me", h.me)
}

// Guard builds the per-route permission check backed by the Authorizer port.
func (h *Handler) Guard() httpx.Guard {
	return func(required permission.Permission) fiber.Handler {
		return func(c fiber.Ctx) error {
			p, err := httpx.PrincipalOf(c)
			if err != nil {
				return err
			}
			if err := h.authorizer.Authorize(c.Context(), p, required); err != nil {
				return err
			}
			return c.Next()
		}
	}
}

func bearer(c fiber.Ctx) string {
	h := c.Get(fiber.HeaderAuthorization)
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

func safeMethod(m string) bool {
	return m == fiber.MethodGet || m == fiber.MethodHead || m == fiber.MethodOptions
}

// Authenticate resolves the caller from a bearer token or the session cookie
// and stores the Principal. Cookie-authenticated requests that change state
// must come from an allowed Origin (CSRF defence on top of SameSite=Lax).
func (h *Handler) Authenticate() fiber.Handler {
	return func(c fiber.Ctx) error {
		if tok := bearer(c); tok != "" {
			p, err := h.queries.Bearer(c.Context(), tok)
			if err != nil {
				return err
			}
			httpx.SetPrincipal(c, p)
			return c.Next()
		}
		cookie := c.Cookies(SessionCookie)
		if cookie == "" {
			return errx.Unauthorized("authentication required")
		}
		if !safeMethod(c.Method()) && !h.originAllowed(c) {
			return errx.Forbidden("cross-origin request refused")
		}
		p, err := h.queries.Session(c.Context(), cookie)
		if err != nil {
			// Any other failure says nothing about the session.
			var ex *errx.Error
			if errors.As(err, &ex) && ex.Type == errx.TypeAuthorization {
				h.clearSession(c)
			}
			return err
		}
		httpx.SetPrincipal(c, p)
		return c.Next()
	}
}

func (h *Handler) originAllowed(c fiber.Ctx) bool {
	origin := c.Get(fiber.HeaderOrigin)
	if origin == "" {
		return false // browsers always send Origin on cross-site and unsafe requests
	}
	for _, o := range h.opts.AllowedOrigins {
		if origin == o {
			return true
		}
	}
	return false
}

type loginState struct {
	State    string `json:"s"`
	Verifier string `json:"v"`
	Nonce    string `json:"n"`
	Next     string `json:"x,omitempty"`
}

// localPath keeps only same-origin relative paths (no open redirects).
func localPath(next string) string {
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.HasPrefix(next, "/\\") || strings.ContainsAny(next, "\r\n") {
		return "/"
	}
	return next
}

func (h *Handler) setCookie(c fiber.Ctx, name, value, path string, maxAge time.Duration) {
	c.Cookie(&fiber.Cookie{
		Name: name, Value: value, Path: path, MaxAge: int(maxAge.Seconds()),
		HTTPOnly: true, Secure: h.opts.CookieSecure, SameSite: fiber.CookieSameSiteLaxMode,
	})
}

func (h *Handler) clearSession(c fiber.Ctx) { h.setCookie(c, SessionCookie, "", "/", -time.Second) }

func (h *Handler) login(c fiber.Ctx) error {
	l, err := h.commands.BeginLogin(c.Context())
	if err != nil {
		return err
	}
	raw, err := json.Marshal(loginState{State: l.State, Verifier: l.Verifier, Nonce: l.Nonce, Next: localPath(c.Query("next"))})
	if err != nil {
		return errx.Wrap(err, "encode login state", errx.TypeInternal)
	}
	sealed, err := h.box.SealString(raw)
	if err != nil {
		return errx.Wrap(err, "seal login state", errx.TypeInternal)
	}
	h.setCookie(c, LoginCookie, sealed, "/auth", loginTTL)
	return c.Redirect().Status(fiber.StatusSeeOther).To(l.URL)
}

// failure sends the browser back to the SPA login page with a short reason
// (never provider internals).
func (h *Handler) failure(c fiber.Ctx, reason string) error {
	h.setCookie(c, LoginCookie, "", "/auth", -time.Second)
	return c.Redirect().Status(fiber.StatusSeeOther).To(h.opts.PublicURL + "/login?error=" + url.QueryEscape(reason))
}

func (h *Handler) callback(c fiber.Ctx) error {
	if e := c.Query("error"); e != "" {
		h.log.Warn("authorization refused", "error", e, "description", c.Query("error_description"))
		return h.failure(c, "denied")
	}
	sealed := c.Cookies(LoginCookie)
	if sealed == "" {
		return h.failure(c, "expired")
	}
	raw, err := h.box.OpenString(sealed)
	var st loginState
	if err != nil || json.Unmarshal(raw, &st) != nil {
		return h.failure(c, "expired")
	}
	if subtle.ConstantTimeCompare([]byte(st.State), []byte(c.Query("state"))) != 1 || st.State == "" {
		return h.failure(c, "state")
	}
	grant, err := h.commands.CompleteLogin(c.Context(), c.Query("code"), st.Verifier)
	if err != nil {
		h.log.Warn("login failed", "err", err)
		return h.failure(c, "failed")
	}
	h.setCookie(c, LoginCookie, "", "/auth", -time.Second)
	h.setCookie(c, SessionCookie, grant.Token, "/", time.Until(grant.ExpiresAt))
	return c.Redirect().Status(fiber.StatusSeeOther).To(h.opts.PublicURL + localPath(st.Next))
}

func (h *Handler) logout(c fiber.Ctx) error {
	if !h.originAllowed(c) {
		return errx.Forbidden("cross-origin request refused")
	}
	redirect, err := h.commands.Logout(c.Context(), c.Cookies(SessionCookie))
	if err != nil {
		return err
	}
	h.clearSession(c)
	return c.JSON(fiber.Map{"redirect": redirect})
}

// MeResponse is the wire shape of GET /api/v1/me.
type MeResponse struct {
	User           MeUser   `json:"user"`
	Tenant         MeTenant `json:"tenant"`
	OrganizationID string   `json:"organization_id"`
	Permissions    []string `json:"permissions"`
	Edition        string   `json:"edition"`
}

// MeUser is the signed-in person.
type MeUser struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	Name  string `json:"name"`
}

// MeTenant is the tenant the caller works in.
type MeTenant struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (h *Handler) me(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	tenant, err := h.tenants.Resolve(c.Context(), p.Organization)
	if err != nil {
		return err
	}
	perms := permission.Strings(p.Permissions)
	if perms == nil {
		perms = []string{}
	}
	return c.JSON(MeResponse{
		User:           MeUser{ID: p.User.String(), Email: p.Email, Name: p.Name},
		Tenant:         MeTenant{ID: p.Tenant.String(), Name: tenant.Name},
		OrganizationID: p.Organization.String(),
		Permissions:    perms,
		Edition:        h.opts.Edition,
	})
}
