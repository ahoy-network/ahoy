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

	r.Get("/admin/connectors/:id/run", guard(permission.AdminAccess), h.get)
	r.Post("/admin/connectors/:id/run", guard(permission.AdminAccess), h.ask)
	r.Get("/admin/connectors/:id/run/log", guard(permission.AdminAccess), h.log)

	r.Get("/bots/runs", guard(permission.AdminAccess), h.all)
	r.Post("/bots/runs/:id/off", guard(permission.AdminAccess), h.turnOff)
	r.Put("/bots/runs/:id/runner", guard(permission.AdminAccess), h.move)
	r.Get("/bots/runners", guard(permission.AdminAccess), h.runners)
	r.Post("/bots/runners", guard(permission.AdminAccess), h.addRunner)
	r.Patch("/bots/runners/:id", guard(permission.AdminAccess), h.renameRunner)
	r.Post("/bots/runners/:id/key", guard(permission.AdminAccess), h.changeRunnerKey)
	r.Delete("/bots/runners/:id", guard(permission.AdminAccess), h.removeRunner)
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
	Runner       string `json:"runner"`  // none, unchosen, online or silent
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

// Listed is a bot, or a connector with code, in GET /bots/runs.
type Listed struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"` // bot or connector
	Name    string `json:"name"`
	OwnerID string `json:"owner_id"`
	On      bool   `json:"on"`
	State   string `json:"state"`
	// MemoryMB is the most it may use while it is on.
	MemoryMB int `json:"memory_mb"`
	// RunnerID is where it runs, empty while nobody chose.
	RunnerID string `json:"runner_id,omitempty"`
}

// Runner is a program that runs bots.
type Runner struct {
	ID        string     `json:"id"`
	State     string     `json:"state"` // online or silent
	Name      string     `json:"name"`
	Hint      string     `json:"hint"`
	Version   string     `json:"version,omitempty"`
	MemoryMB  int        `json:"memory_mb,omitempty"`
	CPUs      int        `json:"cpus,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	SeenAt    *time.Time `json:"seen_at,omitempty"`
	// Secret is only in the answer that made it.
	Secret string `json:"secret,omitempty"`
}

func runnerToWire(r botrun.Runner) Runner {
	return Runner{ID: r.ID.String(), State: string(r.State(time.Now())), Name: r.Name, Hint: r.Hint, Version: r.Machine.Version,
		MemoryMB: r.Machine.MemoryMB, CPUs: r.Machine.CPUs, CreatedAt: r.CreatedAt, SeenAt: r.SeenAt}
}

// NameRequest is the body of POST /bots/runners and PATCH /bots/runners/:id.
type NameRequest struct {
	Name string `json:"name"`
}

// MoveRequest is the body of PUT /bots/runs/:id/runner.
type MoveRequest struct {
	RunnerID string `json:"runner_id"`
}

func errBody() error { return errx.Validation("request body must be valid JSON") }

// of returns who asks and the bot of the route.
func of(c fiber.Ctx) (identity.Principal, identity.ProgramID, error) {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return p, identity.ProgramID{}, err
	}
	id, err := identity.ParseProgramID(c.Params("id"))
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
		out[i] = Listed{ID: x.Run.Program.String(), Kind: string(x.Kind), Name: x.Name, OwnerID: x.Owner.String(), On: x.Run.On, State: string(x.Run.Report.State), MemoryMB: x.MemoryMB}
		if !x.Run.Runner.IsZero() {
			out[i].RunnerID = x.Run.Runner.String()
		}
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

func (h *Handler) move(c fiber.Ctx) error {
	p, bot, err := of(c)
	if err != nil {
		return err
	}
	var body MoveRequest
	if err := c.Bind().JSON(&body); err != nil {
		return errBody()
	}
	to, err := identity.ParseBotRunnerID(body.RunnerID)
	if err != nil {
		return err
	}
	if err := h.commands.Move(c.Context(), p.Tenant, p.User, bot, to); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *Handler) runners(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	found, err := h.queries.Runners(c.Context(), p.Tenant)
	if err != nil {
		return err
	}
	out := make([]Runner, len(found))
	for i, r := range found {
		out[i] = runnerToWire(r)
	}
	return c.JSON(out)
}

// runnerOf returns who asks and the runner of the route.
func runnerOf(c fiber.Ctx) (identity.Principal, identity.BotRunnerID, error) {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return p, identity.BotRunnerID{}, err
	}
	id, err := identity.ParseBotRunnerID(c.Params("id"))
	return p, id, err
}

func issued(c fiber.Ctx, made botrun.Issued) error {
	out := runnerToWire(made.Runner)
	out.Secret = made.Secret
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(out)
}

func (h *Handler) addRunner(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	var body NameRequest
	if err := c.Bind().JSON(&body); err != nil {
		return errBody()
	}
	made, err := h.commands.AddRunner(c.Context(), p.Tenant, p.User, botrun.Name(body))
	if err != nil {
		return err
	}
	c.Status(fiber.StatusCreated)
	return issued(c, made)
}

func (h *Handler) renameRunner(c fiber.Ctx) error {
	p, id, err := runnerOf(c)
	if err != nil {
		return err
	}
	var body NameRequest
	if err := c.Bind().JSON(&body); err != nil {
		return errBody()
	}
	r, err := h.commands.RenameRunner(c.Context(), p.Tenant, p.User, id, botrun.Name(body))
	if err != nil {
		return err
	}
	return c.JSON(runnerToWire(r))
}

func (h *Handler) changeRunnerKey(c fiber.Ctx) error {
	p, id, err := runnerOf(c)
	if err != nil {
		return err
	}
	made, err := h.commands.ChangeRunnerKey(c.Context(), p.Tenant, p.User, id)
	if err != nil {
		return err
	}
	return issued(c, made)
}

func (h *Handler) removeRunner(c fiber.Ctx) error {
	p, id, err := runnerOf(c)
	if err != nil {
		return err
	}
	if err := h.commands.RemoveRunner(c.Context(), p.Tenant, p.User, id); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}
