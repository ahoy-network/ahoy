// Package machinehttp signs a person in from the ahoy program and shows them
// the machines they are signed in on.
package machinehttp

import (
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/auth"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/machine"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/gofiber/fiber/v3"
)

// Deps are the ports the handler speaks through.
type Deps struct {
	Commands machine.Commands
	Queries  machine.Queries
	SignIns  auth.Commands
	People   person.Queries
	Places   team.Places
}

// Handler serves /auth/device, for the program, and /machines, for the web.
type Handler struct {
	commands machine.Commands
	queries  machine.Queries
	signIns  auth.Commands
	people   person.Queries
	places   team.Places
}

// New builds the handler.
func New(d Deps) *Handler {
	return &Handler{commands: d.Commands, queries: d.Queries, signIns: d.SignIns, people: d.People, places: d.Places}
}

// RegisterPublic mounts what the program calls. It has no session: it signs in
// here, and shows the credential it was given afterwards.
func (h *Handler) RegisterPublic(r fiber.Router) {
	r.Post("/device", h.begin)
	r.Post("/device/token", h.complete)
	r.Get("/device", h.whoami)
	r.Post("/device/logout", h.logout)
}

// Register mounts the routes on an authenticated router (e.g. /api/v1). One's
// own machines need no permission.
func (h *Handler) Register(r fiber.Router, _ httpx.Guard) {
	r.Get("/machines", h.list)
	r.Patch("/machines/:id", h.limit)
	r.Delete("/machines/:id", h.revoke)
}

// Machine is the wire representation. The secret is not in it.
type Machine struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Hint       string     `json:"hint"` // the last characters of the secret
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
	Limited    bool       `json:"limited"`          // to one server
	Server     string     `json:"server,omitempty"` // its address; missing once the person is not in it
}

// Limit is the body of PATCH /machines/:id. Server is the address of the only
// one the machine serves; empty for every server of the person.
type Limit struct {
	Server *string `json:"server"`
}

// Device is the answer to POST /auth/device, named as in RFC 8628.
type Device struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURI         string `json:"verification_uri"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	ExpiresIn               int    `json:"expires_in"` // seconds
	Interval                int    `json:"interval"`   // seconds
}

// TokenRequest is the body of POST /auth/device/token.
type TokenRequest struct {
	DeviceCode string `json:"device_code"`
	Name       string `json:"name"` // of the machine
}

// User is the person who signed in.
type User struct {
	Handle string `json:"handle,omitempty"`
	Name   string `json:"name"`
	Email  string `json:"email"`
}

// Issued is the answer to a finished sign-in: the only time the secret is shown.
type Issued struct {
	Machine Machine `json:"machine"`
	User    User    `json:"user"`
	Secret  string  `json:"secret"`
}

// Whoami is the answer to GET /auth/device. User is the profile in the first
// server of the person. Servers are the ones the machine serves.
type Whoami struct {
	Machine string   `json:"machine"`
	User    User     `json:"user"`
	Servers []Server `json:"servers"`
	Limited bool     `json:"limited,omitempty"` // to one server
}

// Server is one the credential serves, and what the person is called there.
type Server struct {
	Slug   string `json:"slug"`
	Name   string `json:"name"`
	Handle string `json:"handle,omitempty"`
}

// toWire names the server of a limited machine from the ones its person is in.
func toWire(m machine.Machine, mine []team.Team) Machine {
	server := ""
	for _, t := range mine {
		if t.Tenant == m.Only {
			server = t.Slug
		}
	}
	return Machine{
		Limited: !m.Only.IsZero(), Server: server,
		ID: m.ID.String(), Name: m.Name, Hint: m.Hint,
		CreatedAt: m.CreatedAt, LastUsedAt: m.LastUsedAt, RevokedAt: m.RevokedAt,
	}
}

func (h *Handler) begin(c fiber.Ctx) error {
	d, err := h.signIns.BeginDevice(c.Context())
	if err != nil {
		return err
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(Device{
		DeviceCode: d.Code, UserCode: d.UserCode, VerificationURI: d.URL, VerificationURIComplete: d.DirectURL,
		ExpiresIn: int(d.ExpiresIn.Seconds()), Interval: int(d.Interval.Seconds()),
	})
}

// complete checks the name before the code, which is good only once.
func (h *Handler) complete(c fiber.Ctx) error {
	var body TokenRequest
	if err := c.Bind().JSON(&body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	input := machine.SignIn{Name: body.Name}
	if err := input.Validate(); err != nil {
		return err
	}
	p, err := h.signIns.CompleteDevice(c.Context(), body.DeviceCode)
	if err != nil {
		return err
	}
	issued, err := h.commands.SignIn(c.Context(), p.Tenant, p.User, input)
	if err != nil {
		return err
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.Status(fiber.StatusCreated).JSON(Issued{
		Machine: toWire(issued.Machine, nil), User: User{Name: p.Name, Email: p.Email}, Secret: issued.Secret,
	})
}

// access returns who the credential of the request speaks for.
func (h *Handler) access(c fiber.Ctx) (machine.Access, error) {
	scheme, secret, _ := strings.Cut(c.Get(fiber.HeaderAuthorization), " ")
	if !strings.EqualFold(scheme, "Bearer") {
		return machine.Access{}, machine.ErrInvalidSecret()
	}
	return h.commands.Authenticate(c.Context(), strings.TrimSpace(secret))
}

func (h *Handler) whoami(c fiber.Ctx) error {
	a, err := h.access(c)
	if err != nil {
		return err
	}
	teams, err := h.places.Mine(c.Context(), a.User)
	if err != nil {
		return err
	}
	out := Whoami{Machine: a.Name, Limited: !a.Only.IsZero(), Servers: make([]Server, 0, len(teams))}
	for _, t := range teams {
		if !a.Only.IsZero() && a.Only != t.Tenant {
			continue
		}
		p, err := h.people.Get(c.Context(), t.Tenant, a.User)
		var e *errx.Error
		if err != nil && (!errx.As(err, &e) || e.Type != errx.TypeNotFound) { // the profile may be on its way
			return err
		}
		if out.User == (User{}) {
			out.User = User{Handle: p.Handle, Name: p.Name, Email: p.Email}
		}
		out.Servers = append(out.Servers, Server{Slug: t.Slug, Name: t.Name, Handle: p.Handle})
	}
	return c.JSON(out)
}

func (h *Handler) logout(c fiber.Ctx) error {
	a, err := h.access(c)
	if err != nil {
		return err
	}
	if _, err := h.commands.Revoke(c.Context(), a.User, a.Machine); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *Handler) list(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	page, err := httpx.ParsePagination(c)
	if err != nil {
		return err
	}
	res, err := h.queries.List(c.Context(), p.User, c.Query("former") == "true", page)
	if err != nil {
		return err
	}
	mine, err := h.places.Mine(c.Context(), p.User)
	if err != nil {
		return err
	}
	out := query.Paginated[Machine]{Items: make([]Machine, 0, len(res.Items)), Page: res.Page}
	for _, m := range res.Items {
		out.Items = append(out.Items, toWire(m, mine))
	}
	return c.JSON(out)
}

// limit is for the web alone: a machine that could lift its own limit would have
// none.
func (h *Handler) limit(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseMachineID(c.Params("id"))
	if err != nil {
		return errx.NotFound("machine not found")
	}
	var body Limit
	if err := c.Bind().JSON(&body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	if body.Server == nil {
		return errx.Validation("server is required; empty means every server").WithDetail("field", "server")
	}
	mine, err := h.places.Mine(c.Context(), p.User)
	if err != nil {
		return err
	}
	var only identity.TenantID
	for _, t := range mine {
		if t.Slug == *body.Server {
			only = t.Tenant
		}
	}
	if *body.Server != "" && only.IsZero() {
		return errx.Validation("you are in no server with that address").WithDetail("field", "server")
	}
	m, err := h.commands.Limit(c.Context(), p.User, id, only)
	if err != nil {
		return err
	}
	return c.JSON(toWire(m, mine))
}

func (h *Handler) revoke(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseMachineID(c.Params("id"))
	if err != nil {
		return errx.NotFound("machine not found")
	}
	m, err := h.commands.Revoke(c.Context(), p.User, id)
	if err != nil {
		return err
	}
	mine, err := h.places.Mine(c.Context(), p.User)
	if err != nil {
		return err
	}
	return c.JSON(toWire(m, mine))
}
