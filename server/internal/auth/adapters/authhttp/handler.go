// Package authhttp exposes sign-in over Fiber: the BFF login flow
// (/auth/login, /auth/callback, /auth/logout), the authentication middleware
// (session cookie or bearer token), the permission Guard, /api/v1/me and
// /api/v1/account.
package authhttp

import (
	"context"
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
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
	"github.com/ahoy-network/ahoy/server/internal/team"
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
	places     team.Places
	teams      team.Commands
	joining    team.Joining
	box        *secretbox.Box
	opts       Options
	log        *slog.Logger
}

// New builds the handler.
func New(c auth.Commands, q auth.Queries, a auth.Authorizer, places team.Places, teams team.Commands, joining team.Joining, box *secretbox.Box, opts Options, log *slog.Logger) *Handler {
	return &Handler{commands: c, queries: q, authorizer: a, places: places, teams: teams, joining: joining, box: box, opts: opts, log: log}
}

// RegisterAuth mounts the unauthenticated /auth routes on app.
func (h *Handler) RegisterAuth(r fiber.Router) {
	r.Get("/auth/login", h.login)
	r.Get("/auth/callback", h.callback)
	r.Post("/auth/logout", h.logout)
}

// Glance is what someone sees of a team they are in from any other: how many
// things wait for them there, and the version of its logo, empty without one.
type Glance struct {
	Pending int
	Logo    string
}

// Glancer tells it, without asking the identity provider.
type Glancer func(ctx context.Context, tenant identity.TenantID, user identity.UserID) (Glance, error)

// RegisterAccount mounts what is about the person and no team in particular.
func (h *Handler) RegisterAccount(r fiber.Router, glance Glancer, logo team.Logo) {
	r.Post("/api/v1/account/join", h.join)
	r.Get("/api/v1/account/invitations", h.received(logo))
	r.Post("/api/v1/account/invitations/:id", h.answer)
	r.Get("/api/v1/account/teams", h.glances(glance))
	r.Get("/api/v1/account", h.account)
	r.Post("/api/v1/account/teams", h.createTeam)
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

// Authenticate resolves the caller from a bearer token or the session cookie,
// and the team from the route: the one in its address or, without one, the one
// they signed in to. It stores the Principal, with what the person may do in
// that team, and is NotFound for a team they are not in.
func (h *Handler) Authenticate() fiber.Handler {
	return func(c fiber.Ctx) error {
		p, err := h.caller(c)
		if err != nil {
			return err
		}
		if p, err = h.enter(c, p); err != nil {
			return err
		}
		httpx.SetPrincipal(c, p)
		return c.Next()
	}
}

// caller says who asks. Cookie-authenticated requests that change state must
// come from an allowed Origin (CSRF defence on top of SameSite=Lax).
func (h *Handler) caller(c fiber.Ctx) (identity.Principal, error) {
	if tok := bearer(c); tok != "" {
		return h.queries.Bearer(c.Context(), tok)
	}
	cookie := c.Cookies(SessionCookie)
	if cookie == "" {
		return identity.Principal{}, errx.Unauthorized("authentication required")
	}
	if !safeMethod(c.Method()) && !h.originAllowed(c) {
		return identity.Principal{}, errx.Forbidden("cross-origin request refused")
	}
	p, err := h.queries.Session(c.Context(), cookie)
	if hasType(err, errx.TypeAuthorization) { // any other failure says nothing about the session
		h.clearSession(c)
	}
	return p, err
}

func hasType(err error, t errx.Type) bool {
	var ex *errx.Error
	return errors.As(err, &ex) && ex.Type == t
}

// enter puts the caller in the team of the route. The token already says what
// they may do in the team they signed in to, unless their role has changed since.
func (h *Handler) enter(c fiber.Ctx, p identity.Principal) (identity.Principal, error) {
	slug := httpx.TeamOf(c)
	home, err := h.places.Admit(c.Context(), p.Tenant, p.User)
	if slug == "" && home.RoleChanged {
		slug = home.Slug
	}
	if slug == "" || (err == nil && home.Slug == slug && !home.RoleChanged) {
		return p, err
	}
	if err != nil && !hasType(err, errx.TypeNotFound) {
		return p, err
	}
	place, err := h.places.Enter(c.Context(), team.Visitor{User: p.User, Name: p.Name, Email: p.Email}, slug)
	if err != nil {
		return p, err
	}
	p.Tenant, p.Organization, p.Permissions = place.Tenant, place.Organization, place.Standing.Permissions
	return p, nil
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
	Slug string `json:"slug"` // its address: /s/<slug>
}

// AccountResponse is the body of GET /api/v1/account. Teams has the one the
// person has been in for longest first.
type AccountResponse struct {
	User  MeUser     `json:"user"`
	Teams []MeTenant `json:"teams"`
	// MayCreate is that they may create another team.
	MayCreate bool `json:"may_create"`
}

// CreateTeamRequest is the body of POST /api/v1/account/teams.
type CreateTeamRequest struct {
	Name string `json:"name"`
}

func (h *Handler) createTeam(c fiber.Ctx) error {
	p, err := h.caller(c)
	if err != nil {
		return err
	}
	var body CreateTeamRequest
	if err := c.Bind().JSON(&body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	t, err := h.teams.Create(c.Context(), team.Visitor{User: p.User, Name: p.Name, Email: p.Email}, team.Create(body))
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(tenantOf(t))
}

func (h *Handler) account(c fiber.Ctx) error {
	p, err := h.caller(c)
	if err != nil {
		return err
	}
	mine, err := h.places.Mine(c.Context(), p.User)
	if err != nil {
		return err
	}
	out := AccountResponse{User: MeUser{ID: p.User.String(), Email: p.Email, Name: p.Name}, Teams: []MeTenant{}}
	// Not knowing only hides a button.
	if out.MayCreate, err = h.places.MayCreate(c.Context(), p.User); err != nil {
		h.log.Warn("cannot tell who may create a team", "err", err)
	}
	in := false
	for _, t := range mine {
		in = in || t.Tenant == p.Tenant
		out.Teams = append(out.Teams, tenantOf(t))
	}
	if !in { // just signed in for the first time, or not there any more
		home, err := h.places.Admit(c.Context(), p.Tenant, p.User)
		if err == nil {
			out.Teams = append(out.Teams, tenantOf(home.Team))
		} else if !hasType(err, errx.TypeNotFound) {
			return err
		}
	}
	return c.JSON(out)
}

// TeamGlance is an item of GET /api/v1/account/teams.
type TeamGlance struct {
	ID      string `json:"id"`
	Pending int    `json:"pending"`
	Logo    string `json:"logo,omitempty"` // the v of /pictures/team/<id>?v=
}

func (h *Handler) glances(glance Glancer) fiber.Handler {
	return func(c fiber.Ctx) error {
		p, err := h.caller(c)
		if err != nil {
			return err
		}
		mine, err := h.places.Mine(c.Context(), p.User)
		if err != nil {
			return err
		}
		items := make([]TeamGlance, len(mine))
		for i, t := range mine {
			g, err := glance(c.Context(), t.Tenant, p.User)
			if err != nil {
				return err
			}
			items[i] = TeamGlance{ID: t.Tenant.String(), Pending: g.Pending, Logo: g.Logo}
		}
		return c.JSON(fiber.Map{"items": items})
	}
}

func tenantOf(t team.Team) MeTenant {
	return MeTenant{ID: t.Tenant.String(), Name: t.Name, Slug: t.Slug}
}

func (h *Handler) me(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	in, err := h.places.Admit(c.Context(), p.Tenant, p.User)
	if err != nil {
		return err
	}
	perms := permission.Strings(p.Permissions)
	if perms == nil {
		perms = []string{}
	}
	return c.JSON(MeResponse{
		User:           MeUser{ID: p.User.String(), Email: p.Email, Name: p.Name},
		Tenant:         tenantOf(in.Team),
		OrganizationID: p.Organization.String(),
		Permissions:    perms,
		Edition:        h.opts.Edition,
	})
}
