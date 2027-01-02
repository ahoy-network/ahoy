// Package botpackhttp exposes the packages of bots over Fiber: an administrator
// uploads one, and the person in charge of the bot configures it.
package botpackhttp

import (
	"bytes"
	"io"
	"strconv"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/setting"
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

	r.Get("/catalog/connectors", guard(permission.AdminAccess), h.catalog)
	r.Get("/catalog/connectors/:known/content", guard(permission.AdminAccess), h.download)
	r.Post("/catalog/connectors/:known/package", guard(permission.AdminAccess), h.take)

	r.Put("/admin/connectors/:id/package", guard(permission.AdminAccess), h.install)
	r.Get("/admin/connectors/:id/setup", guard(permission.AdminAccess), h.get)
	r.Get("/admin/connectors/:id/setup/manifest", guard(permission.AdminAccess), h.manifest)
	r.Patch("/admin/connectors/:id/setup", guard(permission.AdminAccess), h.configure)
}

// UploadRequest is the body of POST /bots/packages.
type UploadRequest struct {
	Size int64 `json:"size"`
}

// Package is an upload on its way. Kind, Name and About come once it is
// complete.
type Package struct {
	ID        string `json:"id"`
	Received  int64  `json:"received"`
	Ready     bool   `json:"ready"`
	PartBytes int    `json:"part_bytes"`     // the most to send at once
	Kind      string `json:"kind,omitempty"` // bot or connector
	Name      string `json:"name,omitempty"`
	About     string `json:"about,omitempty"`
}

func packageToWire(p botpack.Package) Package {
	out := Package{ID: p.ID.String(), Received: p.Received, Ready: p.Manifest != nil, PartBytes: botpack.PartBytes}
	if p.Manifest != nil {
		out.Kind, out.Name, out.About = string(p.Manifest.Kind), p.Manifest.Name, p.Manifest.About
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
	Values        map[string]*string    `json:"values"`
	Conversations *int                  `json:"conversations"`
	Environments  *int                  `json:"environments"`
	WhileWorking  *botpack.WhileWorking `json:"while_working"` // steer, queue or empty
	TurnMinutes   *int                  `json:"turn_minutes"`  // zero goes back to the package
	BotCanAsk     *bool                 `json:"bot_can_ask"`
	Published     map[string]bool       `json:"published"` // public pages, by id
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
	Access    string   `json:"access"` // owner, public or channel
	Beside    string   `json:"beside"` // shared, turns, or empty for one that opens in another tab
	On        bool     `json:"on"`
	Addresses []string `json:"addresses"`
}

// Setup is what a bot has.
type Setup struct {
	Name          string          `json:"name"`
	About         string          `json:"about"`
	Settings      []setting.Field `json:"settings"`
	Missing       []string        `json:"missing"` // the settings it cannot start without
	Conversations Number          `json:"conversations"`
	Environments  Number          `json:"environments"`
	WhileWorking  string          `json:"while_working"`   // steer or queue
	Turns         *botpack.Turns  `json:"turns,omitempty"` // of one with a page that is used by turns
	Pages         []Page          `json:"pages"`
	UpdatedAt     time.Time       `json:"updated_at"`
}

func (h *Handler) setupToWire(s botpack.Setup) Setup {
	conversations, environments := s.AtOnce()
	out := Setup{
		Name: s.Manifest.Name, About: s.Manifest.About, Settings: make([]setting.Field, len(s.Manifest.Settings)), Missing: s.Missing(),
		Conversations: Number{Value: conversations, Max: s.Manifest.Scale.Conversations.Max, Chosen: s.Conversations != 0},
		Environments:  Number{Value: environments, Max: s.Manifest.Scale.Environments.Max, Chosen: s.Environments != 0},
		WhileWorking:  string(s.While()),
		Pages:         make([]Page, len(s.Manifest.Pages)),
		UpdatedAt:     s.UpdatedAt,
	}
	if turns, ok := s.Turns(); ok {
		out.Turns = &turns
	}
	for i, p := range s.Manifest.Pages {
		w := Page{ID: p.ID, Name: p.Name, Access: string(p.Access), Beside: string(p.Beside.Mode), On: s.Serves(p), Addresses: []string{}}
		for n := 1; n <= environments && h.site.Has(); n++ {
			address := h.site.Address(botpack.PlacePage{Program: s.Program, Page: p.ID, Place: n})
			w.Addresses = append(w.Addresses, address+p.Path)
		}
		out.Pages[i] = w
	}
	for i, x := range s.Manifest.Settings {
		_, chosen := s.Values[x.ID]
		if x.Type == setting.Secret {
			_, chosen = s.Secrets[x.ID]
		}
		out.Settings[i] = x.Show(s.Value(x), chosen)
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

// Known is a connector that comes with Ahoy.
type Known struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	About   string `json:"about"`
	Example bool   `json:"example"` // to be read and changed
}

func (h *Handler) catalog(c fiber.Ctx) error {
	all := botpack.Catalog()
	out := make([]Known, len(all))
	for i, k := range all {
		out[i] = Known{ID: k.ID, Name: k.Manifest.Name, About: k.Manifest.About, Example: k.Example}
	}
	return c.JSON(fiber.Map{"items": out})
}

func (h *Handler) download(c fiber.Ctx) error {
	k, err := botpack.KnownBy(c.Params("known"))
	if err != nil {
		return err
	}
	return httpx.SendFile(c, httpx.File{Name: k.ID + ".zip", Size: int64(len(k.Content)), Content: io.NopCloser(bytes.NewReader(k.Content))})
}

func (h *Handler) take(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	pack, err := h.commands.Take(c.Context(), p.Tenant, p.User, c.Params("known"))
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(packageToWire(pack))
}

// of returns who asks and the bot of the route.
func of(c fiber.Ctx) (identity.Principal, identity.ProgramID, error) {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return p, identity.ProgramID{}, err
	}
	id, err := identity.ParseProgramID(c.Params("id"))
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
