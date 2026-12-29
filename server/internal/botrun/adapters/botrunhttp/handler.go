// Package botrunhttp exposes the running of bots over Fiber: to the person in
// charge of each, to whoever administers the team, and to the runner.
package botrunhttp

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/botrun"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/gofiber/fiber/v3"
)

// Handler serves the run of a workspace, /bots and /runner.
type Handler struct {
	commands botrun.Commands
	queries  botrun.Queries
	service  botrun.Service
	lines    Lines
	waitFor  time.Duration
}

// New builds the handler. A runner that asks for work waits for it that long.
func New(commands botrun.Commands, queries botrun.Queries, service botrun.Service, lines Lines, waitFor time.Duration) *Handler {
	return &Handler{commands: commands, queries: queries, service: service, lines: lines, waitFor: waitFor}
}

// Register mounts the routes on an authenticated router (e.g. /api/v1).
func (h *Handler) Register(r fiber.Router, guard httpx.Guard) {
	r.Get("/workspaces/:id/run", guard(permission.WorkspaceRead), h.get)
	r.Post("/workspaces/:id/run", guard(permission.WorkspaceWrite), h.ask)
	r.Get("/workspaces/:id/run/log", guard(permission.WorkspaceRead), h.log)

	r.Get("/bots/runs", guard(permission.AdminAccess), h.all)
	r.Post("/bots/runs/:id/off", guard(permission.AdminAccess), h.turnOff)
	r.Get("/bots/runner", guard(permission.AdminAccess), h.runner)
	r.Put("/bots/runner", guard(permission.AdminAccess), h.addRunner)
	r.Delete("/bots/runner", guard(permission.AdminAccess), h.removeRunner)
}

// Run is how a bot is.
type Run struct {
	On bool `json:"on"`
	// State is what the runner last said, empty when it said nothing.
	State   string `json:"state"`
	Detail  string `json:"detail,omitempty"`
	Serving bool   `json:"serving"` // it answers, maybe with the version before
	// Up is how many environments answer, of the ones there have to be.
	Up           int    `json:"up"`
	Environments int    `json:"environments"`
	Current      bool   `json:"current"` // the runner already knows what is wanted
	Runner       string `json:"runner"`  // none, online or silent
	// Missing are the settings it cannot start without.
	Missing []string   `json:"missing"`
	At      *time.Time `json:"at,omitempty"`
}

func toWire(s botrun.Status) Run {
	out := Run{On: s.Run.On, State: string(s.Run.Report.State), Detail: s.Run.Report.Detail, Serving: s.Run.Report.Serving,
		Up: s.Run.Report.Up, Environments: s.Environments, Current: s.Current, Runner: string(s.Runner), Missing: s.Missing}
	if !s.Run.Report.At.IsZero() {
		out.At = &s.Run.Report.At
	}
	return out
}

// AskRequest is the body of POST /workspaces/:id/run.
type AskRequest struct {
	Action string `json:"action"`
}

// Log is the answer of GET /workspaces/:id/run/log.
type Log struct {
	Text string `json:"text"`
}

// Listed is a bot in GET /bots/runs.
type Listed struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	OwnerID string `json:"owner_id"`
	On      bool   `json:"on"`
	State   string `json:"state"`
}

// Runner is the program that runs the bots. State is none when there is none.
type Runner struct {
	State     string     `json:"state"`
	Name      string     `json:"name,omitempty"`
	Hint      string     `json:"hint,omitempty"`
	Version   string     `json:"version,omitempty"`
	MemoryMB  int        `json:"memory_mb,omitempty"`
	CPUs      int        `json:"cpus,omitempty"`
	CreatedAt *time.Time `json:"created_at,omitempty"`
	SeenAt    *time.Time `json:"seen_at,omitempty"`
	// Secret is only in the answer that made it.
	Secret string `json:"secret,omitempty"`
}

func runnerToWire(r botrun.Runner) Runner {
	out := Runner{State: string(r.State(time.Now()))}
	if r.ID.IsZero() {
		return out
	}
	out.Name, out.Hint, out.Version, out.MemoryMB, out.CPUs = r.Name, r.Hint, r.Machine.Version, r.Machine.MemoryMB, r.Machine.CPUs
	out.CreatedAt, out.SeenAt = &r.CreatedAt, r.SeenAt
	return out
}

// AddRequest is the body of PUT /bots/runner.
type AddRequest struct {
	Name string `json:"name"`
}

func errBody() error { return errx.Validation("request body must be valid JSON") }

// of returns who asks and the bot of the route.
func of(c fiber.Ctx) (identity.Principal, identity.WorkspaceID, error) {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return p, identity.WorkspaceID{}, err
	}
	id, err := identity.ParseWorkspaceID(c.Params("id"))
	return p, id, err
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
	return c.JSON(toWire(s))
}

func (h *Handler) ask(c fiber.Ctx) error {
	p, bot, err := of(c)
	if err != nil {
		return err
	}
	var body AskRequest
	if err := c.Bind().JSON(&body); err != nil {
		return errBody()
	}
	s, err := h.commands.Ask(c.Context(), p.Tenant, p.User, bot, botrun.Ask{Action: botrun.Action(body.Action)})
	if err != nil {
		return err
	}
	return c.JSON(toWire(s))
}

func (h *Handler) log(c fiber.Ctx) error {
	p, bot, err := of(c)
	if err != nil {
		return err
	}
	text, err := h.queries.Log(c.Context(), p.Tenant, p.User, bot)
	if err != nil {
		return err
	}
	return c.JSON(Log{Text: text})
}

func (h *Handler) all(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	found, err := h.queries.All(c.Context(), p.Tenant)
	if err != nil {
		return err
	}
	out := make([]Listed, len(found))
	for i, x := range found {
		out[i] = Listed{ID: x.Run.Workspace.String(), Name: x.Name, OwnerID: x.Owner.String(), On: x.Run.On, State: string(x.Run.Report.State)}
	}
	return c.JSON(out)
}

func (h *Handler) turnOff(c fiber.Ctx) error {
	p, bot, err := of(c)
	if err != nil {
		return err
	}
	if err := h.commands.TurnOff(c.Context(), p.Tenant, p.User, bot); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *Handler) runner(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	r, err := h.queries.Runner(c.Context(), p.Tenant)
	if err != nil {
		return err
	}
	return c.JSON(runnerToWire(r))
}

func (h *Handler) addRunner(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	var body AddRequest
	if err := c.Bind().JSON(&body); err != nil {
		return errBody()
	}
	made, err := h.commands.AddRunner(c.Context(), p.Tenant, p.User, botrun.Add(body))
	if err != nil {
		return err
	}
	out := runnerToWire(made.Runner)
	out.Secret = made.Secret
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(out)
}

func (h *Handler) removeRunner(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	if err := h.commands.RemoveRunner(c.Context(), p.Tenant, p.User); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}
