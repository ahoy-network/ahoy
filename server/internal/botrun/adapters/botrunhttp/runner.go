package botrunhttp

import (
	"strconv"
	"strings"

	"github.com/ahoy-network/ahoy/server/internal/botrun"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/gofiber/fiber/v3"
)

// RegisterRunner mounts what a runner calls. It has no session: it shows its
// credential in every request.
func (h *Handler) RegisterRunner(r fiber.Router) {
	r.Post("/work", h.work)
	r.Post("/bots/:id/report", h.report)
	r.Post("/bots/:id/key/:place", h.key)
	r.Get("/bots/:id/package/:package", h.pack)
	r.Put("/bots/:id/log", h.passLog)
	r.Get("/pages", h.pages)
}

// WorkRequest is the body of POST /runner/work. Mark is the one of the last
// answer, empty the first time.
type WorkRequest struct {
	Mark     string `json:"mark"`
	Version  string `json:"version"`
	MemoryMB int    `json:"memory_mb"`
	CPUs     int    `json:"cpus"`
}

// Bot is how one has to be.
type Bot struct {
	ID       string `json:"id"`
	Handle   string `json:"handle"`
	On       bool   `json:"on"`
	Gone     bool   `json:"gone,omitempty"` // nothing of it has to be left
	Restarts int64  `json:"restarts"`
	Wipes    int64  `json:"wipes"`
	Wiped    int64  `json:"wiped"` // the wipes the runner said it did
	Revision int64  `json:"revision"`
	// What follows is for one that has to be on.
	Package       string              `json:"package,omitempty"`
	Env           map[string]string   `json:"env,omitempty"`
	Files         map[string]string   `json:"files,omitempty"`
	Environments  int                 `json:"environments,omitempty"`
	Conversations int                 `json:"conversations,omitempty"`
	Places        []map[string]string `json:"places,omitempty"` // what each environment gets alone
	MemoryMB      int                 `json:"memory_mb,omitempty"`
	CPU           float64             `json:"cpu,omitempty"`
}

// Work is the answer of POST /runner/work. Bots is absent when the mark is the
// one that was sent.
type Work struct {
	Mark string   `json:"mark"`
	Bots []Bot    `json:"bots"`
	Logs []string `json:"logs"`
	// Pages is that the runner has to open GET /runner/pages.
	Pages bool `json:"pages"`
}

// ReportRequest is the body of POST /runner/bots/:id/report.
type ReportRequest struct {
	State    string `json:"state"`
	Detail   string `json:"detail"`
	Serving  bool   `json:"serving"`
	Up       int    `json:"up"`
	Revision int64  `json:"revision"`
	Restarts int64  `json:"restarts"`
	Wipes    int64  `json:"wipes"`
	Gone     bool   `json:"gone"`
}

// Key is the answer of POST /runner/bots/:id/key/:place.
type Key struct {
	Secret string `json:"secret"`
}

func (h *Handler) caller(c fiber.Ctx) (botrun.Runner, error) {
	secret, ok := strings.CutPrefix(c.Get(fiber.HeaderAuthorization), "Bearer ")
	if !ok {
		return botrun.Runner{}, botrun.ErrInvalidSecret()
	}
	return h.service.Authenticate(c.Context(), secret)
}

func (h *Handler) about(c fiber.Ctx) (botrun.Runner, identity.WorkspaceID, error) {
	r, err := h.caller(c)
	if err != nil {
		return r, identity.WorkspaceID{}, err
	}
	id, err := identity.ParseWorkspaceID(c.Params("id"))
	return r, id, err
}

func (h *Handler) work(c fiber.Ctx) error {
	r, err := h.caller(c)
	if err != nil {
		return err
	}
	var body WorkRequest
	if err := c.Bind().JSON(&body); err != nil {
		return errBody()
	}
	w, err := h.service.Work(c.Context(), r, botrun.Machine{Version: body.Version, MemoryMB: body.MemoryMB, CPUs: body.CPUs}, body.Mark, h.waitFor)
	if err != nil {
		return err
	}
	out := Work{Mark: w.Mark, Pages: w.Pages, Logs: []string{}}
	for _, d := range w.Bots {
		b := Bot{ID: d.Workspace.String(), Handle: d.Handle, On: d.On, Gone: d.Gone, Restarts: d.Restarts, Wipes: d.Wipes, Wiped: d.Wiped, Revision: d.Revision,
			Env: d.Env, Files: d.Files, Environments: d.Environments, Conversations: d.Conversations, Places: d.Places, MemoryMB: d.MemoryMB, CPU: d.CPU}
		if d.On {
			b.Package = d.Package.String()
		}
		out.Bots = append(out.Bots, b)
	}
	if w.Mark != body.Mark && out.Bots == nil {
		out.Bots = []Bot{}
	}
	for _, id := range w.Logs {
		out.Logs = append(out.Logs, id.String())
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(out)
}

func (h *Handler) report(c fiber.Ctx) error {
	r, bot, err := h.about(c)
	if err != nil {
		return err
	}
	var body ReportRequest
	if err := c.Bind().JSON(&body); err != nil {
		return errBody()
	}
	err = h.service.Report(c.Context(), r, bot, botrun.Report{State: botrun.State(body.State), Detail: body.Detail, Serving: body.Serving, Up: body.Up,
		Revision: body.Revision, Restarts: body.Restarts, Wipes: body.Wipes, Gone: body.Gone})
	if err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *Handler) key(c fiber.Ctx) error {
	r, bot, err := h.about(c)
	if err != nil {
		return err
	}
	place, err := strconv.Atoi(c.Params("place"))
	if err != nil {
		return botrun.NotFound()
	}
	secret, err := h.service.Key(c.Context(), r, bot, place)
	if err != nil {
		return err
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(Key{Secret: secret})
}

func (h *Handler) pack(c fiber.Ctx) error {
	r, bot, err := h.about(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseBotPackageID(c.Params("package"))
	if err != nil {
		return botrun.NotFound()
	}
	content, err := h.service.Package(c.Context(), r, bot, id)
	if err != nil {
		return err
	}
	// Its size is only known once it is written.
	return httpx.SendFile(c, httpx.File{Name: "package.tar", Size: -1, Content: content})
}

func (h *Handler) passLog(c fiber.Ctx) error {
	r, bot, err := h.about(c)
	if err != nil {
		return err
	}
	if len(c.Body()) > botrun.MaxLogBytes {
		return errx.Validation("the log is larger than what is passed on")
	}
	if err := h.service.PassLog(c.Context(), r, bot, botrun.Log{Text: string(c.Body())}); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}
