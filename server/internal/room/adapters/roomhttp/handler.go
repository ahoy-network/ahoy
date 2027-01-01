// Package roomhttp exposes the room use cases over Fiber.
package roomhttp

import (
	"strconv"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/gofiber/fiber/v3"
)

// Handler serves /rooms. It depends only on the Commands/Queries ports.
type Handler struct {
	commands room.Commands
	queries  room.Queries
}

// New builds the handler.
func New(commands room.Commands, queries room.Queries) *Handler {
	return &Handler{commands: commands, queries: queries}
}

// Register mounts the routes on an authenticated router (e.g. /api/v1). The
// guard checks the team permission; the service adds the role in the room.
// Someone who may only read can still join and leave.
func (h *Handler) Register(r fiber.Router, guard httpx.Guard) {
	r.Get("/dms", guard(permission.RoomRead), h.listDMs)
	r.Post("/dms", guard(permission.MessageSend), h.openDM)
	r.Get("/rooms", guard(permission.RoomRead), h.list)
	r.Post("/rooms", guard(permission.RoomWrite), h.create)
	h.registerCreation(r, guard) // before :id, which would take its path
	r.Get("/rooms/:id", guard(permission.RoomRead), h.get)
	r.Patch("/rooms/:id", guard(permission.RoomWrite), h.update)
	r.Delete("/rooms/:id", guard(permission.RoomWrite), h.delete)
	r.Post("/rooms/:id/transfer", guard(permission.RoomWrite), h.transfer)
	r.Post("/rooms/:id/join", guard(permission.RoomRead), h.join)
	r.Post("/rooms/:id/leave", guard(permission.RoomRead), h.leave)
	r.Get("/rooms/:id/members", guard(permission.RoomRead), h.members)
	r.Post("/rooms/:id/members", guard(permission.RoomWrite), h.addMember)
	r.Patch("/rooms/:id/members/:member", guard(permission.RoomWrite), h.changeRole)
	r.Put("/rooms/:id/members/:member/hears", guard(permission.RoomWrite), h.changeHears)
	r.Delete("/rooms/:id/members/:member", guard(permission.RoomWrite), h.removeMember)
	r.Put("/rooms/:id/agents/:workspace/trusted", guard(permission.MessageSend), h.trust(true))
	r.Delete("/rooms/:id/agents/:workspace/trusted", guard(permission.MessageSend), h.trust(false))
	r.Get("/workspaces/:id/trusted", guard(permission.RoomRead), h.trusting)
	h.registerInvitations(r, guard)
}

// Room is the wire representation, as the caller sees it. A direct message is
// a room of kind dm.
type Room struct {
	ID           string        `json:"id"`
	Kind         string        `json:"kind"`
	Slug         string        `json:"slug"`
	Name         string        `json:"name"`
	Topic        string        `json:"topic"`
	Visibility   string        `json:"visibility"`
	JoinPolicy   string        `json:"join_policy"`
	WakeMode     string        `json:"wake_mode"`
	AgentsPaused bool          `json:"agents_paused"`
	Role         string        `json:"role"`    // the caller's; empty when not a member
	Actions      []room.Action `json:"actions"` // what that role allows
	People       int           `json:"people"`
	Agents       int           `json:"agents"`
	Guests       int           `json:"guests,omitempty"`  // of those people; a listing does not count them
	Between      string        `json:"between,omitempty"` // of a direct message: people, agents, or mixed
	With         []Member      `json:"with,omitempty"`    // of a direct message: everyone else in it
	CreatedAt    time.Time     `json:"created_at"`
	UpdatedAt    time.Time     `json:"updated_at"`

	ContextRequiresApproval bool `json:"context_requires_approval"`
	// Default is that everyone who arrives in the team starts here.
	Default bool `json:"default"`
}

// Member is the wire representation of a person or an agent in a room.
type Member struct {
	ID            string    `json:"id"`
	Kind          string    `json:"kind"`
	UserID        string    `json:"user_id"` // the person, or the agent's owner
	WorkspaceID   string    `json:"workspace_id,omitempty"`
	Handle        string    `json:"handle"`
	Name          string    `json:"name"`
	Role          string    `json:"role"`
	EffectiveRole string    `json:"effective_role"`  // an agent's is capped by its owner's
	Hears         string    `json:"hears,omitempty"` // of an agent of the caller, besides the room's wake_mode: notices or all
	Guest         bool      `json:"guest,omitempty"` // of the server, or an agent of one
	JoinedAt      time.Time `json:"joined_at"`
}

// CreateRequest is the body of POST /rooms.
type CreateRequest struct {
	Slug       string `json:"slug"`
	Name       string `json:"name"`
	Topic      string `json:"topic"`
	Visibility string `json:"visibility"`
	JoinPolicy string `json:"join_policy"`
	WakeMode   string `json:"wake_mode"`

	ContextRequiresApproval bool `json:"context_requires_approval"`
}

// UpdateRequest is the body of PATCH /rooms/:id. Absent fields do not change.
type UpdateRequest struct {
	Slug         *string          `json:"slug"`
	Name         *string          `json:"name"`
	Topic        *string          `json:"topic"`
	Visibility   *room.Visibility `json:"visibility"`
	JoinPolicy   *room.JoinPolicy `json:"join_policy"`
	WakeMode     *room.WakeMode   `json:"wake_mode"`
	AgentsPaused *bool            `json:"agents_paused"`

	ContextRequiresApproval *bool `json:"context_requires_approval"`
}

// TransferRequest is the body of POST /rooms/:id/transfer.
type TransferRequest struct {
	MemberID identity.MemberID `json:"member_id"`
}

// AddMemberRequest is the body of POST /rooms/:id/members: a person of the
// team, or one of the caller's own agents.
type AddMemberRequest struct {
	UserID      identity.UserID      `json:"user_id"`
	WorkspaceID identity.WorkspaceID `json:"workspace_id"`
	Role        room.Role            `json:"role"`
}

// ChangeRoleRequest is the body of PATCH /rooms/:id/members/:member.
type ChangeRoleRequest struct {
	Role room.Role `json:"role"`
}

// ChangeHearsRequest is the body of PUT /rooms/:id/members/:member/hears.
type ChangeHearsRequest struct {
	Hears room.Hears `json:"hears"`
}

// OpenDMRequest is the body of POST /dms: a person or an agent.
type OpenDMRequest struct {
	UserID      identity.UserID      `json:"user_id"`
	WorkspaceID identity.WorkspaceID `json:"workspace_id"`
}

func toWire(v room.View) Room {
	out := Room{
		ID: v.ID.String(), Kind: string(v.Kind), Slug: v.Slug, Name: v.Name, Topic: v.Topic,
		Visibility: string(v.Visibility), JoinPolicy: string(v.JoinPolicy), WakeMode: string(v.WakeMode), AgentsPaused: v.AgentsPaused,
		Role: string(v.Role), Actions: v.Allowed(v.Role), People: v.People, Agents: v.Agents, Guests: v.Guests, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
		ContextRequiresApproval: v.ContextRequiresApproval, Between: string(v.Between()), Default: v.Default,
	}
	for _, p := range v.With {
		out.With = append(out.With, memberToWire(p))
	}
	return out
}

func memberToWire(p room.Profile) Member {
	m := Member{
		ID: p.ID.String(), Kind: string(p.Kind), UserID: p.User.String(), Handle: p.Handle, Name: p.Name,
		Role: string(p.Role), EffectiveRole: string(p.EffectiveRole()), Guest: p.Guest, JoinedAt: p.JoinedAt,
	}
	if p.Kind == room.KindAgent {
		m.WorkspaceID = p.Workspace.String()
	}
	return m
}

// memberFor is memberToWire for viewer: what reaches an agent is told only to
// its owner.
func memberFor(viewer identity.UserID) func(room.Profile) Member {
	return func(p room.Profile) Member {
		m := memberToWire(p)
		if p.User == viewer {
			m.Hears = string(p.Hears)
		}
		return m
	}
}

func pageToWire[T, W any](res query.Paginated[T], convert func(T) W) query.Paginated[W] {
	out := query.Paginated[W]{Items: make([]W, 0, len(res.Items)), Page: res.Page}
	for _, x := range res.Items {
		out.Items = append(out.Items, convert(x))
	}
	return out
}

// target is the caller and the room in the path. A malformed id names nothing.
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

func memberParam(c fiber.Ctx) (identity.MemberID, error) {
	id, err := identity.ParseMemberID(c.Params("member"))
	if err != nil {
		return id, errx.NotFound("member not found")
	}
	return id, nil
}

func bind(c fiber.Ctx, body any) error {
	if err := c.Bind().JSON(body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	return nil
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
	filter := room.Filter{Kind: room.KindRoom}
	if raw := c.Query("joined"); raw != "" {
		joined, err := strconv.ParseBool(raw)
		if err != nil {
			return errx.Validation("joined must be true or false")
		}
		filter.Joined = &joined
	}
	res, err := h.queries.List(c.Context(), p.Tenant, p.User, filter, page)
	if err != nil {
		return err
	}
	return c.JSON(pageToWire(res, toWire))
}

func (h *Handler) listDMs(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	page, err := httpx.ParsePagination(c)
	if err != nil {
		return err
	}
	res, err := h.queries.List(c.Context(), p.Tenant, p.User, room.Filter{Kind: room.KindDM}, page)
	if err != nil {
		return err
	}
	return c.JSON(pageToWire(res, toWire))
}

func (h *Handler) openDM(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	var body OpenDMRequest
	if err := bind(c, &body); err != nil {
		return err
	}
	v, err := h.commands.OpenDM(c.Context(), p.Tenant, p.User, room.OpenDM{User: body.UserID, Workspace: body.WorkspaceID})
	if err != nil {
		return err
	}
	httpx.SetLocation(c, "/rooms/"+v.ID.String())
	return c.Status(fiber.StatusCreated).JSON(toWire(v))
}

func (h *Handler) create(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	var body CreateRequest
	if err := bind(c, &body); err != nil {
		return err
	}
	v, err := h.commands.Create(c.Context(), p.Tenant, p.User, room.Settings{
		Slug: body.Slug, Name: body.Name, Topic: body.Topic,
		Visibility: room.Visibility(body.Visibility), JoinPolicy: room.JoinPolicy(body.JoinPolicy), WakeMode: room.WakeMode(body.WakeMode),
		ContextRequiresApproval: body.ContextRequiresApproval,
	})
	if err != nil {
		return err
	}
	httpx.SetLocation(c, "/rooms/"+v.ID.String())
	return c.Status(fiber.StatusCreated).JSON(toWire(v))
}

func (h *Handler) get(c fiber.Ctx) error {
	p, id, err := target(c)
	if err != nil {
		return err
	}
	v, err := h.queries.Get(c.Context(), p.Tenant, p.User, id)
	if err != nil {
		return err
	}
	return c.JSON(toWire(v))
}

func (h *Handler) update(c fiber.Ctx) error {
	p, id, err := target(c)
	if err != nil {
		return err
	}
	var body UpdateRequest
	if err := bind(c, &body); err != nil {
		return err
	}
	v, err := h.commands.Update(c.Context(), p.Tenant, p.User, id, room.Update(body))
	if err != nil {
		return err
	}
	return c.JSON(toWire(v))
}

func (h *Handler) delete(c fiber.Ctx) error {
	p, id, err := target(c)
	if err != nil {
		return err
	}
	if err := h.commands.Delete(c.Context(), p.Tenant, p.User, id); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *Handler) transfer(c fiber.Ctx) error {
	p, id, err := target(c)
	if err != nil {
		return err
	}
	var body TransferRequest
	if err := bind(c, &body); err != nil {
		return err
	}
	v, err := h.commands.Transfer(c.Context(), p.Tenant, p.User, id, body.MemberID)
	if err != nil {
		return err
	}
	return c.JSON(toWire(v))
}

func (h *Handler) join(c fiber.Ctx) error {
	p, id, err := target(c)
	if err != nil {
		return err
	}
	v, err := h.commands.Join(c.Context(), p.Tenant, p.User, id)
	if err != nil {
		return err
	}
	return c.JSON(toWire(v))
}

func (h *Handler) leave(c fiber.Ctx) error {
	p, id, err := target(c)
	if err != nil {
		return err
	}
	if err := h.commands.Leave(c.Context(), p.Tenant, p.User, id); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *Handler) members(c fiber.Ctx) error {
	p, id, err := target(c)
	if err != nil {
		return err
	}
	page, err := httpx.ParsePagination(c)
	if err != nil {
		return err
	}
	res, err := h.queries.Members(c.Context(), p.Tenant, p.User, id, page)
	if err != nil {
		return err
	}
	return c.JSON(pageToWire(res, memberFor(p.User)))
}

func (h *Handler) addMember(c fiber.Ctx) error {
	p, id, err := target(c)
	if err != nil {
		return err
	}
	var body AddMemberRequest
	if err := bind(c, &body); err != nil {
		return err
	}
	if body.UserID.IsZero() == body.WorkspaceID.IsZero() {
		return errx.Validation("send either user_id or workspace_id")
	}
	var added room.Profile
	if body.WorkspaceID.IsZero() {
		added, err = h.commands.AddPerson(c.Context(), p.Tenant, p.User, id, room.AddPerson{User: body.UserID, Role: body.Role})
	} else {
		added, err = h.commands.AddAgent(c.Context(), p.Tenant, p.User, id, room.AddAgent{Workspace: body.WorkspaceID, Role: body.Role})
	}
	if err != nil {
		return err
	}
	httpx.SetLocation(c, "/rooms/"+id.String()+"/members/"+added.ID.String())
	return c.Status(fiber.StatusCreated).JSON(memberToWire(added))
}

func (h *Handler) changeRole(c fiber.Ctx) error {
	p, id, err := target(c)
	if err != nil {
		return err
	}
	member, err := memberParam(c)
	if err != nil {
		return err
	}
	var body ChangeRoleRequest
	if err := bind(c, &body); err != nil {
		return err
	}
	m, err := h.commands.ChangeRole(c.Context(), p.Tenant, p.User, id, member, room.ChangeRole{Role: body.Role})
	if err != nil {
		return err
	}
	return c.JSON(memberToWire(m))
}

// trust lets an agent of the caller write in a room without their review, or not.
func (h *Handler) trust(on bool) fiber.Handler {
	return func(c fiber.Ctx) error {
		p, id, err := target(c)
		if err != nil {
			return err
		}
		workspace, err := identity.ParseWorkspaceID(c.Params("workspace"))
		if err != nil {
			return errx.NotFound("agent not found")
		}
		if err := h.commands.Trust(c.Context(), p.Tenant, p.User, id, workspace, on); err != nil {
			return err
		}
		return c.SendStatus(fiber.StatusNoContent)
	}
}

func (h *Handler) trusting(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	workspace, err := identity.ParseWorkspaceID(c.Params("id"))
	if err != nil {
		return errx.NotFound("agent not found")
	}
	found, err := h.queries.Trusting(c.Context(), p.Tenant, p.User, workspace)
	if err != nil {
		return err
	}
	out := make([]Room, len(found))
	for i, v := range found {
		out[i] = toWire(v)
	}
	return c.JSON(fiber.Map{"items": out})
}

func (h *Handler) changeHears(c fiber.Ctx) error {
	p, id, err := target(c)
	if err != nil {
		return err
	}
	member, err := memberParam(c)
	if err != nil {
		return err
	}
	var body ChangeHearsRequest
	if err := bind(c, &body); err != nil {
		return err
	}
	m, err := h.commands.ChangeHears(c.Context(), p.Tenant, p.User, id, member, room.ChangeHears(body))
	if err != nil {
		return err
	}
	return c.JSON(memberFor(p.User)(m))
}

func (h *Handler) removeMember(c fiber.Ctx) error {
	p, id, err := target(c)
	if err != nil {
		return err
	}
	member, err := memberParam(c)
	if err != nil {
		return err
	}
	if err := h.commands.RemoveMember(c.Context(), p.Tenant, p.User, id, member); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}
