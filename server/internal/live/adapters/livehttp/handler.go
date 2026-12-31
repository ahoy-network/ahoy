// Package livehttp exposes live notices as server-sent events.
package livehttp

import (
	"bufio"
	"context"
	"log/slog"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/live"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/gofiber/fiber/v3"
)

const hereTimeout = 3 * time.Second

// Options are the times of a stream. Zero means the default.
type Options = httpx.StreamOptions

// Handler serves GET /stream.
type Handler struct {
	queries  live.Queries
	presence live.Presence
	log      *slog.Logger
	opts     Options
}

// New builds the handler.
func New(queries live.Queries, presence live.Presence, log *slog.Logger, opts Options) *Handler {
	return &Handler{queries: queries, presence: presence, log: log, opts: opts}
}

// Register mounts the route on an authenticated router (e.g. /api/v1).
func (h *Handler) Register(r fiber.Router, guard httpx.Guard) {
	r.Get("/stream", guard(permission.RoomRead), h.stream)
}

// Messages is the data of a "messages" event: the conversation of the room
// reached that revision.
type Messages struct {
	RoomID string `json:"room_id"`
	Rev    int64  `json:"rev"`
}

func (h *Handler) stream(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	sub := h.queries.Subscribe(p.User, p.Tenant)
	return httpx.SendStream(c, httpx.Stream{
		StreamOptions: h.opts, Ready: sub.Ready(), Done: sub.Done(), Close: sub.Close,
		Alive: func() { h.here(p.Tenant, p.User) },
		Write: func(w *bufio.Writer) { write(w, sub.Take()) },
	})
}

// here says that the person has Ahoy in front of them: the web only keeps this
// stream while its page is visible. Failing to say it does not end the stream.
func (h *Handler) here(tenant identity.TenantID, user identity.UserID) {
	ctx, cancel := context.WithTimeout(context.Background(), hereTimeout)
	defer cancel()
	if err := h.presence.Here(ctx, tenant, user); err != nil {
		h.log.Warn("cannot record that someone is here", "err", err)
	}
}

func write(w *bufio.Writer, s live.Signals) {
	if s.Sync {
		httpx.WriteEvent(w, "sync", struct{}{})
		return // it covers the rest
	}
	if s.Rooms {
		httpx.WriteEvent(w, "rooms", struct{}{})
	}
	if s.Inbox {
		httpx.WriteEvent(w, "inbox", struct{}{})
	}
	if s.Context {
		httpx.WriteEvent(w, "context", struct{}{})
	}
	if s.Agents {
		httpx.WriteEvent(w, "agents", struct{}{})
	}
	if s.Activity {
		httpx.WriteEvent(w, "activity", struct{}{})
	}
	if s.People {
		httpx.WriteEvent(w, "people", struct{}{})
	}
	if s.Presence {
		httpx.WriteEvent(w, "presence", struct{}{})
	}
	if s.Team {
		httpx.WriteEvent(w, "team", struct{}{})
	}
	for room, rev := range s.Messages {
		httpx.WriteEvent(w, "messages", Messages{RoomID: room.String(), Rev: rev})
	}
}
