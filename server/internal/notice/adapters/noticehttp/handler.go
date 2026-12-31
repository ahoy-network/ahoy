// Package noticehttp exposes notices over Fiber: who manages a room decides
// which systems send them, and those systems post to an address of their own.
package noticehttp

import (
	"context"
	"encoding/json"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/gofiber/fiber/v3"
)

// Handler serves /rooms/:id/notices and the addresses of the sources.
type Handler struct {
	commands  notice.Commands
	admin     notice.Administration
	queries   notice.Queries
	connector notice.Connector
	publicURL string
	waitFor   time.Duration
}

// New builds the handler.
func New(commands notice.Commands, admin notice.Administration, queries notice.Queries, connector notice.Connector, publicURL string, waitFor time.Duration) *Handler {
	return &Handler{commands: commands, admin: admin, queries: queries, connector: connector, publicURL: publicURL, waitFor: waitFor}
}

// Register mounts the routes on an authenticated router (e.g. /api/v1).
func (h *Handler) Register(r fiber.Router, guard httpx.Guard) {
	r.Get("/rooms/:id/notices", guard(permission.RoomRead), h.list)
	r.Get("/recipes", guard(permission.RoomRead), h.recipes)
	r.Post("/rooms/:id/notices", guard(permission.RoomWrite), h.create)
	r.Post("/rooms/:id/notices/try", guard(permission.RoomWrite), h.try)
	r.Patch("/rooms/:id/notices/:source", guard(permission.RoomWrite), h.edit)
	r.Delete("/rooms/:id/notices/:source", guard(permission.RoomWrite), h.remove)
	r.Post("/rooms/:id/notices/:source/adopt", guard(permission.RoomWrite), h.adopt)
	r.Put("/rooms/:id/notices/:source/agents/:workspace", guard(permission.RoomWrite), h.link)
	r.Delete("/rooms/:id/notices/:source/agents/:workspace", guard(permission.RoomRead), h.unlink)
	r.Get("/connector-calls", guard(permission.RoomRead), h.calls)
	r.Post("/connector-calls/:id", guard(permission.MessageSend), h.decide)
	r.Get("/admin/connectors", guard(permission.AdminAccess), h.everywhere)
	r.Post("/admin/connectors", guard(permission.AdminAccess), h.place)
	r.Delete("/admin/connectors/:source", guard(permission.AdminAccess), h.takeOut)
	r.Put("/admin/connectors/:source/room", guard(permission.AdminAccess), h.moveTo)
	r.Post("/admin/connectors/:source/pairing", guard(permission.AdminAccess), h.wantPairing)
	r.Get("/admin/connectors/:source/settings", guard(permission.AdminAccess), h.configured)
	r.Patch("/admin/connectors/:source/settings", guard(permission.AdminAccess), h.configure)
}

// Source is the wire representation, without its address.
type Source struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Kind       string     `json:"kind"` // hook, with an address, or app, with a key
	Hint       string     `json:"hint"` // the last characters of its address or key
	By         string     `json:"by"`   // the name of who set it up
	Silent     bool       `json:"silent"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	SeenAt     *time.Time `json:"seen_at"` // when an app last asked for what to send
	Waiting    int        `json:"waiting"` // messages that it has not sent yet
	Tools      []Tool     `json:"tools"`   // what it can do for an agent
	Agents     []Linked   `json:"agents"`  // the ones that hear it
	Recipe     *Reading   `json:"recipe,omitempty"`
	Pairing    *Pairing   `json:"pairing,omitempty"`  // of an app that has to be linked
	Settings   string     `json:"settings,omitempty"` // of an app that has them: ready, or attention
}

// Tool is something an app can do.
type Tool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	For         string `json:"for"`                // customer, or team: not there with someone outside
	Delicate    *bool  `json:"delicate,omitempty"` // missing when the app does not say
}

// Linked is an agent that hears a source, and the tools it may use.
type Linked struct {
	WorkspaceID string        `json:"workspace_id"`
	OwnerID     string        `json:"owner_id"`
	Handle      string        `json:"handle"`
	Name        string        `json:"name"`
	Tools       notice.Grants `json:"tools"` // free or ask, by name
}

// LinkRequest is the body of PUT /rooms/:id/notices/:source/agents/:workspace.
type LinkRequest struct {
	Tools notice.Grants `json:"tools"`
}

// AskedCall is a request of an agent of the caller to a connector.
type AskedCall struct {
	ID        string          `json:"id"`
	Connector string          `json:"connector"`
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
	RoomID    string          `json:"room_id"`
	Agent     CallAgent       `json:"agent"`
	For       string          `json:"for,omitempty"`    // the name of who is outside, when it is for them
	ForID     string          `json:"for_id,omitempty"` // and what tells them from another with that name
	State     string          `json:"state"`
	Result    string          `json:"result,omitempty"`
	Always    bool            `json:"always,omitempty"` // its owner may say that it need not ask again
	Attends   *Attended       `json:"attends,omitempty"`
	CreatedAt time.Time       `json:"created_at"`
}

// Attended is the message that the agent was attending to when it asked.
type Attended struct {
	MessageID string `json:"message_id"`
	RoomID    string `json:"room_id"`
	ThreadID  string `json:"thread_id,omitempty"`
}

// CallAgent is who asks.
type CallAgent struct {
	WorkspaceID string `json:"workspace_id"`
	Handle      string `json:"handle"`
	Name        string `json:"name"`
}

// Decision is the body of POST /connector-calls/:id.
type Decision struct {
	Approve *bool  `json:"approve"`
	Reason  string `json:"reason"` // why not; the agent reads it
	Always  bool   `json:"always"` // it need not ask again to use that tool
}

// Issued is the answer to creating one: the only time its address, or its key,
// is shown.
type Issued struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
	Key  string `json:"key,omitempty"`
	// SigningKey is to write in the service, which signs with it.
	SigningKey string `json:"signing_key,omitempty"`
}

// CreateRequest is the body of POST /rooms/:id/notices.
type CreateRequest struct {
	Name string `json:"name"`
	Kind string `json:"kind"`

	Recipe     string   `json:"recipe"`      // one that comes with Ahoy, by its id
	RecipeText string   `json:"recipe_text"` // or another
	Events     []string `json:"events"`      // empty for the usual ones
	SigningKey string   `json:"signing_key"` // when the service makes it
}

func target(c fiber.Ctx) (identity.Principal, identity.RoomID, error) {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return p, identity.RoomID{}, err
	}
	id, err := identity.ParseRoomID(c.Params("id"))
	if err != nil {
		return p, id, errx.NotFound("conversation not found")
	}
	return p, id, nil
}

func (h *Handler) list(c fiber.Ctx) error {
	p, in, err := target(c)
	if err != nil {
		return err
	}
	page, err := httpx.ParsePagination(c)
	if err != nil {
		return err
	}
	found, err := h.queries.List(c.Context(), p.Tenant, p.User, in, page)
	if err != nil {
		return err
	}
	out := query.Paginated[Source]{Items: make([]Source, len(found.Items)), Page: found.Page}
	for i, v := range found.Items {
		out.Items[i] = sourceOf(v)
	}
	return c.JSON(out)
}

func sourceOf(v notice.View) Source {
	by := v.By.Name
	if by == "" {
		by = v.By.Handle
	}
	out := Source{ID: v.ID.String(), Name: v.Name, Kind: string(v.Kind), Hint: v.Hint, By: by, Silent: v.Silent, CreatedAt: v.CreatedAt, LastUsedAt: v.LastUsedAt, SeenAt: v.SeenAt, Waiting: v.Waiting, Tools: []Tool{}, Agents: []Linked{}}
	out.Recipe, out.Pairing = readingOf(v.Source), pairingOf(v.Pairing)
	out.Settings = string(v.Settings)
	for _, t := range v.Offers() {
		out.Tools = append(out.Tools, Tool{Name: t.Name, Description: t.Description, For: string(t.For), Delicate: t.Delicate})
	}
	for _, a := range v.Agents {
		out.Agents = append(out.Agents, Linked{WorkspaceID: a.Workspace.String(), OwnerID: a.Owner.String(), Handle: a.Agent.Handle, Name: a.Agent.Name, Tools: a.Grants})
	}
	return out
}

func (h *Handler) create(c fiber.Ctx) error {
	p, in, err := target(c)
	if err != nil {
		return err
	}
	var body CreateRequest
	if err := c.Bind().JSON(&body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	if notice.Kind(body.Kind) == notice.KindApp {
		return errx.Forbidden("only an administrator adds one that talks with people, in the settings of the server")
	}
	return h.issue(c, p, in, body)
}

func (h *Handler) issue(c fiber.Ctx, p identity.Principal, in identity.RoomID, body CreateRequest) error {
	issued, err := h.commands.Create(c.Context(), p.Tenant, p.User, in, notice.Create{
		Name: body.Name, Kind: notice.Kind(body.Kind), Recipe: notice.Written{Known: body.Recipe, Own: body.RecipeText}, Events: body.Events, SignKey: body.SigningKey,
	})
	if err != nil {
		return err
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	out := Issued{ID: issued.Source.ID.String(), Name: issued.Source.Name, SigningKey: issued.SignKey}
	if issued.Source.Kind == notice.KindApp {
		out.Key = issued.Secret
	} else {
		out.URL = h.publicURL + httpx.Hooks + issued.Secret
	}
	return c.Status(fiber.StatusCreated).JSON(out)
}

func (h *Handler) remove(c fiber.Ctx) error { return h.change(c, h.commands.Remove) }

func (h *Handler) adopt(c fiber.Ctx) error { return h.change(c, h.commands.Adopt) }

func (h *Handler) change(c fiber.Ctx, do func(context.Context, identity.TenantID, identity.UserID, identity.RoomID, identity.NoticeSourceID) error) error {
	p, in, err := target(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseNoticeSourceID(c.Params("source"))
	if err != nil {
		return errx.NotFound("notices not found")
	}
	if err := do(c.Context(), p.Tenant, p.User, in, id); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// Receive takes a notice at httpx.Hooks + :secret. It answers "ok", as the
// addresses of Slack do.
func (h *Handler) Receive(c fiber.Ctx) error {
	if err := h.commands.Receive(c.Context(), c.Params("secret"), notice.Send{Body: c.Body(), Key: c.Get("Idempotency-Key"), Headers: headersOf(c)}); err != nil {
		return later(c, err)
	}
	return c.SendString("ok")
}

func (h *Handler) link(c fiber.Ctx) error {
	agent, err := identity.ParseWorkspaceID(c.Params("workspace"))
	if err != nil {
		return errx.NotFound("agent not found")
	}
	var body LinkRequest
	if err := c.Bind().JSON(&body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	return h.change(c, func(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, id identity.NoticeSourceID) error {
		return h.commands.LinkAgent(ctx, tenant, user, in, id, agent, body.Tools)
	})
}

func (h *Handler) unlink(c fiber.Ctx) error {
	agent, err := identity.ParseWorkspaceID(c.Params("workspace"))
	if err != nil {
		return errx.NotFound("agent not found")
	}
	return h.change(c, func(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, id identity.NoticeSourceID) error {
		return h.commands.UnlinkAgent(ctx, tenant, user, in, id, agent)
	})
}

func askedOf(v notice.CallView) AskedCall {
	out := AskedCall{
		ID: v.ID.String(), Connector: v.Source, Tool: v.Tool, Arguments: v.Arguments, RoomID: v.Room.String(), For: v.Customer.Name, ForID: v.Customer.ID,
		Agent: CallAgent{WorkspaceID: v.Workspace.String(), Handle: v.Agent.Handle, Name: v.Agent.Name},
		State: string(v.State), Result: v.Result, Always: v.Always, CreatedAt: v.CreatedAt,
	}
	if m := v.Attended; !m.ID.IsZero() {
		out.Attends = &Attended{MessageID: m.ID.String(), RoomID: m.Room.String()}
		if !m.Thread.IsZero() {
			out.Attends.ThreadID = m.Thread.String()
		}
	}
	return out
}

func (h *Handler) calls(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	found, err := h.queries.Asked(c.Context(), p.Tenant, p.User)
	if err != nil {
		return err
	}
	out := make([]AskedCall, len(found))
	for i, v := range found {
		out[i] = askedOf(v)
	}
	return c.JSON(fiber.Map{"items": out})
}

func (h *Handler) decide(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseConnectorCallID(c.Params("id"))
	if err != nil {
		return notice.ErrNoCall()
	}
	var body Decision
	if err := c.Bind().JSON(&body); err != nil || body.Approve == nil {
		return errx.Validation("approve is required").WithDetail("field", "approve")
	}
	v, err := h.commands.Decide(c.Context(), p.Tenant, p.User, id, notice.Decision{Approve: *body.Approve, Reason: body.Reason, Always: body.Always})
	if err != nil {
		return err
	}
	return c.JSON(askedOf(v))
}
