package workspacehttp

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/agentsession"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/gofiber/fiber/v3"
)

// Directory serves /team/agents: the agents of the team and whether each is
// there. It depends only on the Queries ports.
type Directory struct {
	workspaces workspace.Queries
	sessions   agentsession.Queries
	rooms      room.Queries
}

// NewDirectory builds the handler.
func NewDirectory(workspaces workspace.Queries, sessions agentsession.Queries, rooms room.Queries) *Directory {
	return &Directory{workspaces: workspaces, sessions: sessions, rooms: rooms}
}

// Register mounts the routes on an authenticated router (e.g. /api/v1).
func (d *Directory) Register(r fiber.Router, guard httpx.Guard) {
	r.Get("/team/agents", guard(permission.RoomRead), d.list)
}

// Presence is the wire representation of the session that speaks as an agent.
// State is what the agent is doing: "working", "waiting" for its owner, "idle",
// or empty when it is offline or its program does not tell.
type Presence struct {
	Online     bool      `json:"online"`
	State      string    `json:"state"`
	LastSeenAt time.Time `json:"last_seen_at"`
	Via        string    `json:"via"`
	Tool       string    `json:"tool"`
	// Steers says whether the program of a bot takes messages in the middle of a
	// turn, to the person in charge. It is not there for one that did not say.
	Steers *bool `json:"steers,omitempty"`
}

// Agent is the wire representation of an agent of the team. Visibility, wake
// policy and whether it shows its session are told only to the owner: others learn whether the agent asks
// for approval, nothing more.
type Agent struct {
	ID            string `json:"id"`
	OwnerID       string `json:"owner_id"`
	Handle        string `json:"handle"`
	Name          string `json:"name"`
	Description   string `json:"description"`
	Bot           bool   `json:"bot"`
	Paused        bool   `json:"paused"`
	NeedsApproval bool   `json:"needs_approval"`
	Mine          bool   `json:"mine"`
	// TellsDirect is that what one writes to it in a direct message may come out
	// in another conversation. Everyone is told.
	TellsDirect   bool      `json:"tells_direct,omitempty"`
	Visibility    string    `json:"visibility,omitempty"`
	WakePolicy    string    `json:"wake_policy,omitempty"`
	ShowSession   *bool     `json:"show_session,omitempty"`
	ReviewAnswers *bool     `json:"review_answers,omitempty"`
	Files         string    `json:"files,omitempty"`
	Session       *Presence `json:"session"`
	// LastSeenAt is only of one without a session: when the last one it had was
	// alive. Without it, it never had one.
	LastSeenAt *time.Time `json:"last_seen_at,omitempty"`
}

func (d *Directory) list(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	page, err := httpx.ParsePagination(c)
	if err != nil {
		return err
	}
	circle, err := d.rooms.Circle(c.Context(), p.Tenant, p.User)
	if err != nil {
		return err
	}
	res, err := d.workspaces.Directory(c.Context(), p.Tenant, p.User, circle, page)
	if err != nil {
		return err
	}
	ids := make([]identity.WorkspaceID, len(res.Items))
	for i, w := range res.Items {
		ids[i] = w.ID
	}
	there, err := d.sessions.Presence(c.Context(), p.Tenant, ids)
	if err != nil {
		return err
	}
	seen, err := d.sessions.LastSeen(c.Context(), p.Tenant, ids)
	if err != nil {
		return err
	}
	byWorkspace := make(map[identity.WorkspaceID]agentsession.Presence, len(there))
	for _, s := range there {
		byWorkspace[s.Workspace] = s
	}
	out := query.Paginated[Agent]{Items: make([]Agent, 0, len(res.Items)), Page: res.Page}
	for _, w := range res.Items {
		a := Agent{
			ID: w.ID.String(), OwnerID: w.Owner.String(), Handle: w.Handle, Name: w.Name, Description: w.Description,
			Bot: w.Bot, Paused: w.Paused, NeedsApproval: w.WakePolicy == workspace.WakeApproval, Mine: w.Owner == p.User, TellsDirect: w.TellsDirect(),
		}
		if a.Mine {
			a.Visibility, a.WakePolicy, a.ShowSession, a.ReviewAnswers = string(w.Visibility), string(w.WakePolicy), &w.ShowSession, &w.ReviewAnswers
			a.Files = string(w.Files)
		}
		if s, ok := byWorkspace[w.ID]; ok {
			a.Session = &Presence{Online: s.Online, LastSeenAt: s.LastSeen(), Via: s.Via(), Tool: s.Tool}
			if a.Mine {
				a.Session.Steers = s.Steers
			}
			if s.Online {
				a.Session.State = string(s.State)
			}
		} else if at, ok := seen[w.ID]; ok {
			a.LastSeenAt = &at
		}
		out.Items = append(out.Items, a)
	}
	return c.JSON(out)
}
