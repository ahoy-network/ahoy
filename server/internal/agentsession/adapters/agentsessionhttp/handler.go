// Package agentsessionhttp exposes the attached sessions over Fiber.
package agentsessionhttp

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/agentsession"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/gofiber/fiber/v3"
)

// Handler serves /agent-sessions.
type Handler struct{ queries agentsession.Queries }

// New builds the handler.
func New(queries agentsession.Queries) *Handler { return &Handler{queries: queries} }

// Register mounts the routes on an authenticated router (e.g. /api/v1).
func (h *Handler) Register(r fiber.Router, guard httpx.Guard) {
	r.Get("/agent-sessions", guard(permission.WorkspaceRead), h.list)
}

// Session is the wire representation. The id of the session is not told: with
// its credential, it is what makes a request be that session.
type Session struct {
	WorkspaceID string    `json:"workspace_id"`
	Tool        string    `json:"tool"`
	Online      bool      `json:"online"`
	AttachedAt  time.Time `json:"attached_at"`
	LastSeenAt  time.Time `json:"last_seen_at"`
	Via         string    `json:"via"`              // "machine", "key" or "app"
	AppID       string    `json:"app_id,omitempty"` // the connected app, when it is one
}

// List is the body of GET /agent-sessions: one per workspace at most, so it has no
// pages.
type List struct {
	Items []Session `json:"items"`
}

func (h *Handler) list(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	there, err := h.queries.List(c.Context(), p.Tenant, p.User)
	if err != nil {
		return err
	}
	out := List{Items: make([]Session, len(there))}
	for i, s := range there {
		out.Items[i] = Session{WorkspaceID: s.Workspace.String(), Tool: s.Tool, Online: s.Online, AttachedAt: s.AttachedAt, LastSeenAt: s.LastSeen(), Via: s.Via()}
		if app := s.Credential.App; !app.IsZero() {
			out.Items[i].AppID = app.String()
		}
	}
	return c.JSON(out)
}
