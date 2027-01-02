// Package pushmodule assembles the push domain.
package pushmodule

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/botturn"
	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/draft"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/inbox"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/push"
	"github.com/ahoy-network/ahoy/server/internal/push/adapters/pushhttp"
	"github.com/ahoy-network/ahoy/server/internal/push/adapters/pushpg"
	"github.com/ahoy-network/ahoy/server/internal/push/adapters/pushweb"
	"github.com/ahoy-network/ahoy/server/internal/push/pushsvc"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// lookEvery is how late a notice may be, besides what it waits.
const lookEvery = 2 * time.Second

// forgetEvery is how often the devices that nobody uses are deleted.
const forgetEvery = time.Hour

// Deps are the module's dependencies.
type Deps struct {
	Pool      *pgxpool.Pool
	Tx        txn.Runner
	Events    event.Publisher
	Box       *secretbox.Box
	Secret    string // of the server; its key for notices comes from it
	PublicURL string
	Rooms     room.Queries
	Messages  message.Queries
	Drafts    draft.Queries
	Inboxes   inbox.Queries
	Contexts  contextdoc.Queries
	Calls     notice.Queries
	Tools     bottool.Queries
	Turns     botturn.Queries
	Places    team.Places
	Pending   push.Pending
	Log       *slog.Logger
}

// Module is the assembled domain.
type Module struct {
	Commands push.Commands
	Queries  push.Queries
	HTTP     *pushhttp.Handler
	log      *slog.Logger
}

// New wires the module.
func New(d Deps) (Module, error) {
	sender, err := pushweb.New(d.Secret, d.PublicURL, http.DefaultTransport)
	if err != nil {
		return Module{}, err
	}
	repo := pushpg.New(d.Pool, d.Box)
	svc := pushsvc.New(pushsvc.Deps{
		Repository: repo, Finder: repo, Sender: sender, Rooms: d.Rooms, Messages: d.Messages, Drafts: d.Drafts, Inboxes: d.Inboxes,
		Contexts: d.Contexts, Calls: d.Calls, Tools: d.Tools, Turns: d.Turns, Places: d.Places, Pending: d.Pending, Tx: d.Tx, Events: d.Events, PublicURL: d.PublicURL, Log: d.Log,
	})
	return Module{Commands: svc, Queries: svc, HTTP: pushhttp.New(svc, svc), log: d.Log}, nil
}

// Run sends what is due until ctx is done.
func (m Module) Run(ctx context.Context) {
	tick := time.NewTicker(lookEvery)
	defer tick.Stop()
	var forgot time.Time
	for {
		if time.Since(forgot) > forgetEvery {
			forgot = time.Now()
			if err := m.Commands.Forget(ctx); err != nil && ctx.Err() == nil {
				m.log.Warn("cannot delete the devices that nobody uses", "err", err)
			}
		}
		if _, err := m.Commands.SendDue(ctx); err != nil && ctx.Err() == nil {
			m.log.Warn("a notice was not sent to a device", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
