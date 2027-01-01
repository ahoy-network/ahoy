// Package bottoolhttp exposes the tools for bots over Fiber.
package bottoolhttp

import (
	"log/slog"
	"maps"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
	"github.com/ahoy-network/ahoy/server/internal/setting"
	"github.com/gofiber/fiber/v3"
)

// Handler serves /catalog/tools, /admin/tools, /workspaces/:id/tools and
// /tool-calls.
type Handler struct {
	commands bottool.Commands
	queries  bottool.Queries
	opts     Options
}

// Options configure the handler.
type Options struct {
	PublicURL string         // where people come back to after signing in to a tool
	Box       *secretbox.Box // seals what their browser carries meanwhile
	Secure    bool           // its cookie only goes over https
	Log       *slog.Logger
}

// New builds the handler.
func New(commands bottool.Commands, queries bottool.Queries, opts Options) *Handler {
	return &Handler{commands: commands, queries: queries, opts: opts}
}

// Register mounts the routes on an authenticated router (e.g. /api/v1).
func (h *Handler) Register(r fiber.Router, guard httpx.Guard) {
	r.Get("/catalog/tools", guard(permission.AdminAccess), h.catalog)
	r.Get("/admin/tools", guard(permission.AdminAccess), h.list)
	r.Post("/admin/tools", guard(permission.AdminAccess), h.add)
	r.Post("/admin/tools/read", guard(permission.AdminAccess), h.read)
	r.Delete("/admin/tools/:tool", guard(permission.AdminAccess), h.remove)
	r.Put("/admin/tools/:tool/app", guard(permission.AdminAccess), h.register)
	r.Get("/workspaces/:id/tools", guard(permission.WorkspaceRead), h.of)
	r.Put("/workspaces/:id/tools/:tool", guard(permission.WorkspaceWrite), h.connect)
	r.Post("/workspaces/:id/tools/:tool/sign-in", guard(permission.WorkspaceWrite), h.signIn)
	r.Delete("/workspaces/:id/tools/:tool", guard(permission.WorkspaceWrite), h.disconnect)
	r.Put("/workspaces/:id/tools/:tool/rules", guard(permission.WorkspaceWrite), h.rule)
	r.Get("/tool-calls", guard(permission.WorkspaceRead), h.asked)
	r.Post("/tool-calls/:id", guard(permission.WorkspaceWrite), h.decide)
}

// Offer is what a tool says of itself.
type Offer struct {
	Name  string          `json:"name"`
	Title string          `json:"title"`
	About string          `json:"about"`
	Host  string          `json:"host"`
	Asks  []setting.Field `json:"asks"` // without what anyone wrote
	// SignIn is open when people sign in to it, app when an administrator has to
	// register Ahoy there first, or empty.
	SignIn string `json:"sign_in"`
	// SignInAt is the host where they do, which may not be that of the tool.
	SignInAt string `json:"sign_in_at"`
}

// Known is one of those that come with Ahoy.
type Known struct {
	ID string `json:"id"`
	Offer
}

// Tool is one of the team.
type Tool struct {
	ID string `json:"id"`
	Offer
	Reviewed bool      `json:"reviewed"` // it came with Ahoy
	Bots     []string  `json:"bots"`     // the names of the ones that have it
	AddedAt  time.Time `json:"added_at"`
	// AppID is what Ahoy is there, once an administrator registered it, and
	// Redirect what they have to write there. Both only for sign_in app.
	AppID    string `json:"app_id"`
	Redirect string `json:"redirect"`
}

// Choice is one of the team for a bot. What it has is in Asks.
type Choice struct {
	ID string `json:"id"`
	Offer
	Reviewed  bool   `json:"reviewed"`
	SignsIn   bool   `json:"signs_in"` // one may sign in now
	Connected bool   `json:"connected"`
	SignedIn  bool   `json:"signed_in"` // it uses the account of who signed in, and no key
	State     string `json:"state"`     // ok, denied, unreachable, outdated, or empty until the bot tries
	Tools     int    `json:"tools"`     // how many the bot found in it
	// What the bot may do with it, and what it found that it can do.
	Mode       string                    `json:"mode"`
	Exceptions map[string]bottool.Permit `json:"exceptions"`
	Actions    []Action                  `json:"actions"`
}

// Items is the answer of every list.
type Items[T any] struct {
	Items []T `json:"items"`
}

// AddRequest is the body of POST /admin/tools: one of those that come with
// Ahoy, or the text of a server.json.
type AddRequest struct {
	Known       string `json:"known"`
	Description string `json:"description"`
}

// ConnectRequest is the body of PUT /workspaces/:id/tools/:tool.
type ConnectRequest struct {
	Values map[string]*string `json:"values"`
	Mode   string             `json:"mode"` // as in the rules; left out, it stays, or is ask
}

func offer(o bottool.Offer, in bottool.SignIn, at string, asks []setting.Field) Offer {
	return Offer{Name: o.Name, Title: o.Title, About: o.About, Host: o.Host(), Asks: asks, SignIn: string(in), SignInAt: at}
}

func plain(o bottool.Offer, in bottool.SignIn, at string) Offer {
	return offer(o, in, at, bottool.View{Tool: bottool.Tool{Offer: o}}.Fields())
}

func (h *Handler) tool(u bottool.Used) Tool {
	out := Tool{ID: u.ID.String(), Offer: plain(u.Offer, u.SignIn, u.SignInAt), Reviewed: u.Reviewed, Bots: append([]string{}, u.Bots...), AddedAt: u.AddedAt}
	if u.SignIn == bottool.SignInApp {
		out.Redirect = h.opts.PublicURL + Callback
		if u.App != nil {
			out.AppID = u.App.ID
		}
	}
	return out
}

func choice(v bottool.View) Choice {
	out := Choice{ID: v.ID.String(), Offer: offer(v.Offer, v.SignIn, v.SignInAt, v.Fields()), Reviewed: v.Reviewed, SignsIn: v.SignsIn(), Exceptions: map[string]bottool.Permit{}, Actions: []Action{}}
	if v.Connected != nil {
		out.Connected, out.State, out.Tools = true, string(v.Connected.State), v.Connected.Count
		out.SignedIn = v.Connected.Grant != nil
		out.Mode = string(v.Connected.Rules.Mode)
		maps.Copy(out.Exceptions, v.Connected.Rules.Exceptions)
		for _, a := range v.Connected.Actions {
			out.Actions = append(out.Actions, Action{Name: a.Name, Title: a.Title, Kind: string(v.Known(a).Kind())})
		}
	}
	return out
}

func (h *Handler) catalog(c fiber.Ctx) error {
	out := Items[Known]{Items: []Known{}}
	for _, k := range bottool.Catalog() {
		out.Items = append(out.Items, Known{ID: k.ID, Offer: plain(k.Offer, k.SignIn, "")})
	}
	return c.JSON(out)
}

func (h *Handler) list(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	all, err := h.queries.List(c.Context(), p.Tenant)
	if err != nil {
		return err
	}
	out := Items[Tool]{Items: make([]Tool, len(all))}
	for i, u := range all {
		out.Items[i] = h.tool(u)
	}
	return c.JSON(out)
}

func body(c fiber.Ctx, into any) error {
	if err := c.Bind().JSON(into); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	return nil
}

func (h *Handler) read(c fiber.Ctx) error {
	var in AddRequest
	if err := body(c, &in); err != nil {
		return err
	}
	t, err := h.queries.Preview(c.Context(), in.Description)
	if err != nil {
		return err
	}
	return c.JSON(plain(t.Offer, t.SignIn, t.SignInAt))
}

func (h *Handler) add(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	var in AddRequest
	if err := body(c, &in); err != nil {
		return err
	}
	var t bottool.Tool
	if in.Known != "" {
		t, err = h.commands.Add(c.Context(), p.Tenant, p.User, in.Known)
	} else {
		t, err = h.commands.Describe(c.Context(), p.Tenant, p.User, in.Description)
	}
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(h.tool(bottool.Used{Tool: t}))
}

func (h *Handler) remove(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseBotToolID(c.Params("tool"))
	if err != nil {
		return bottool.NotFound()
	}
	if err := h.commands.Remove(c.Context(), p.Tenant, p.User, id); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func bot(c fiber.Ctx) (identity.Principal, identity.WorkspaceID, error) {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return p, identity.WorkspaceID{}, err
	}
	id, err := identity.ParseWorkspaceID(c.Params("id"))
	if err != nil {
		return p, id, errx.NotFound("workspace not found")
	}
	return p, id, nil
}

func (h *Handler) of(c fiber.Ctx) error {
	p, ws, err := bot(c)
	if err != nil {
		return err
	}
	all, err := h.queries.Of(c.Context(), p.Tenant, p.User, ws)
	if err != nil {
		return err
	}
	out := Items[Choice]{Items: make([]Choice, len(all))}
	for i, v := range all {
		out.Items[i] = choice(v)
	}
	return c.JSON(out)
}

func (h *Handler) connect(c fiber.Ctx) error {
	p, ws, err := bot(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseBotToolID(c.Params("tool"))
	if err != nil {
		return bottool.NotFound()
	}
	var in ConnectRequest
	if err := body(c, &in); err != nil {
		return err
	}
	v, err := h.commands.Connect(c.Context(), p.Tenant, p.User, ws, id, bottool.Connect{Values: in.Values, Mode: bottool.Mode(in.Mode)})
	if err != nil {
		return err
	}
	return c.JSON(choice(v))
}

func (h *Handler) disconnect(c fiber.Ctx) error {
	p, ws, err := bot(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseBotToolID(c.Params("tool"))
	if err != nil {
		return bottool.NotFound()
	}
	if err := h.commands.Disconnect(c.Context(), p.Tenant, p.User, ws, id); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}
