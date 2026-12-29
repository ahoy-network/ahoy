// Package botpackhttp exposes the packages of bots over Fiber: an administrator
// uploads one, and the person in charge of the bot configures it.
package botpackhttp

import (
	"strconv"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/gofiber/fiber/v3"
)

// Handler serves /bots/packages and the setup of a workspace.
type Handler struct {
	commands botpack.Commands
	queries  botpack.Queries
	site     botpack.Site
}

// New builds the handler.
func New(commands botpack.Commands, queries botpack.Queries, site botpack.Site) *Handler {
	return &Handler{commands: commands, queries: queries, site: site}
}

// Register mounts the routes on an authenticated router (e.g. /api/v1). A
// package is code that will run, so only an administrator brings one.
func (h *Handler) Register(r fiber.Router, guard httpx.Guard) {
	r.Post("/bots/packages", guard(permission.AdminAccess), h.start)
	r.Put("/bots/packages/:id/content", guard(permission.AdminAccess), h.append)
	r.Put("/workspaces/:id/package", guard(permission.AdminAccess), h.install)
	r.Get("/workspaces/:id/setup", guard(permission.WorkspaceRead), h.get)
	r.Get("/workspaces/:id/setup/manifest", guard(permission.WorkspaceRead), h.manifest)
	r.Patch("/workspaces/:id/setup", guard(permission.WorkspaceWrite), h.configure)
}

// UploadRequest is the body of POST /bots/packages.
type UploadRequest struct {
	Size int64 `json:"size"`
}

// Package is an upload on its way. Name and About come once it is complete.
type Package struct {
	ID        string `json:"id"`
	Received  int64  `json:"received"`
	Ready     bool   `json:"ready"`
	PartBytes int    `json:"part_bytes"` // the most to send at once
	Name      string `json:"name,omitempty"`
	About     string `json:"about,omitempty"`
}

func packageToWire(p botpack.Package) Package {
	out := Package{ID: p.ID.String(), Received: p.Received, Ready: p.Manifest != nil, PartBytes: botpack.PartBytes}
	if p.Manifest != nil {
		out.Name, out.About = p.Manifest.Name, p.Manifest.About
	}
	return out
}

// InstallRequest is the body of PUT /workspaces/:id/package.
type InstallRequest struct {
	PackageID string `json:"package_id"`
}

// ConfigureRequest is the body of PATCH /workspaces/:id/setup. Absent fields do
// not change; a null value, or a zero, goes back to what the package says.
type ConfigureRequest struct {
	Values        map[string]*string `json:"values"`
	Conversations *int               `json:"conversations"`
	Environments  *int               `json:"environments"`
	Published     map[string]bool    `json:"published"` // public pages, by id
}

// Setting is one the package declares, with what it has now. The value of a
// secret is never here: only whether there is one.
type Setting struct {
	ID        string           `json:"id"`
	Name      string           `json:"name"`
	Hint      string           `json:"hint,omitempty"`
	Type      string           `json:"type"`
	Multiline bool             `json:"multiline,omitempty"`
	Required  bool             `json:"required,omitempty"`
	Options   []botpack.Option `json:"options,omitempty"`
	Min       *float64         `json:"min,omitempty"`
	Max       *float64         `json:"max,omitempty"`
	Default   string           `json:"default"`
	Value     string           `json:"value"`
	Chosen    bool             `json:"chosen"` // by the person, instead of the default
}

// Number is one of the scale, and the most it can be.
type Number struct {
	Value  int  `json:"value"`
	Max    int  `json:"max"`
	Chosen bool `json:"chosen"`
}

// Page is one the bot has on the web. Addresses has one for each environment, in
// their order, and is empty when this server has no place for pages.
type Page struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Access    string   `json:"access"` // owner or public
	On        bool     `json:"on"`
	Addresses []string `json:"addresses"`
}

// Setup is what a bot has.
type Setup struct {
	Name          string    `json:"name"`
	About         string    `json:"about"`
	Settings      []Setting `json:"settings"`
	Missing       []string  `json:"missing"` // the settings it cannot start without
	Conversations Number    `json:"conversations"`
	Environments  Number    `json:"environments"`
	Pages         []Page    `json:"pages"`
	UpdatedAt     time.Time `json:"updated_at"`
}

func (h *Handler) setupToWire(s botpack.Setup) Setup {
	conversations, environments := s.AtOnce()
	out := Setup{
		Name: s.Manifest.Name, About: s.Manifest.About, Settings: make([]Setting, len(s.Manifest.Settings)), Missing: s.Missing(),
		Conversations: Number{Value: conversations, Max: s.Manifest.Scale.Conversations.Max, Chosen: s.Conversations != 0},
		Environments:  Number{Value: environments, Max: s.Manifest.Scale.Environments.Max, Chosen: s.Environments != 0},
		Pages:         make([]Page, len(s.Manifest.Pages)),
		UpdatedAt:     s.UpdatedAt,
	}
	for i, p := range s.Manifest.Pages {
		w := Page{ID: p.ID, Name: p.Name, Access: string(p.Access), On: s.Serves(p), Addresses: []string{}}
		for n := 1; n <= environments && h.site.Has(); n++ {
			address := h.site.Address(botpack.PlacePage{Workspace: s.Workspace, Page: p.ID, Place: n})
			w.Addresses = append(w.Addresses, address+p.Path)
		}
		out.Pages[i] = w
	}
	for i, x := range s.Manifest.Settings {
		w := Setting{
			ID: x.ID, Name: x.Name, Hint: x.Hint, Type: string(x.Type), Multiline: x.Multiline, Required: x.Required,
			Options: x.Options, Min: x.Min, Max: x.Max, Default: string(x.Default),
		}
		if x.Type == botpack.TypeSecret {
			_, w.Chosen = s.Secrets[x.ID]
		} else {
			w.Value = s.Value(x)
			_, w.Chosen = s.Values[x.ID]
		}
		out.Settings[i] = w
	}
	return out
}

func (h *Handler) start(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	var body UploadRequest
	if err := c.Bind().JSON(&body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	pack, err := h.commands.Start(c.Context(), p.Tenant, p.User, botpack.Upload(body))
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(packageToWire(pack))
}

func (h *Handler) append(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseBotPackageID(c.Params("id"))
	if err != nil {
		return botpack.NotFound()
	}
	offset, err := strconv.ParseInt(c.Query("offset"), 10, 64)
	if err != nil {
		return errx.Validation("offset must say where the part goes")
	}
	pack, err := h.commands.Append(c.Context(), p.Tenant, p.User, id, botpack.Part{Offset: offset, Data: c.Body()})
	if err != nil {
		return err
	}
	return c.JSON(packageToWire(pack))
}

// of returns who asks and the bot of the route.
func of(c fiber.Ctx) (identity.Principal, identity.WorkspaceID, error) {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return p, identity.WorkspaceID{}, err
	}
	id, err := identity.ParseWorkspaceID(c.Params("id"))
	return p, id, err
}

func (h *Handler) install(c fiber.Ctx) error {
	p, bot, err := of(c)
	if err != nil {
		return err
	}
	var body InstallRequest
	if err := c.Bind().JSON(&body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	id, err := identity.ParseBotPackageID(body.PackageID)
	if err != nil {
		return err
	}
	s, err := h.commands.Install(c.Context(), p.Tenant, p.User, bot, id)
	if err != nil {
		return err
	}
	return c.JSON(h.setupToWire(s))
}

func (h *Handler) get(c fiber.Ctx) error {
	p, bot, err := of(c)
	if err != nil {
		return err
	}
	s, err := h.queries.Get(c.Context(), p.Tenant, p.User, bot)
	if err != nil {
		return err
	}
	return c.JSON(h.setupToWire(s))
}

// Manifest is the bot.yaml of a bot, as it was uploaded.
type Manifest struct {
	Text string `json:"text"`
}

func (h *Handler) manifest(c fiber.Ctx) error {
	p, bot, err := of(c)
	if err != nil {
		return err
	}
	text, err := h.queries.Manifest(c.Context(), p.Tenant, p.User, bot)
	if err != nil {
		return err
	}
	return c.JSON(Manifest{Text: text})
}

func (h *Handler) configure(c fiber.Ctx) error {
	p, bot, err := of(c)
	if err != nil {
		return err
	}
	var body ConfigureRequest
	if err := c.Bind().JSON(&body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	s, err := h.commands.Configure(c.Context(), p.Tenant, p.User, bot, botpack.Configure(body))
	if err != nil {
		return err
	}
	return c.JSON(h.setupToWire(s))
}
