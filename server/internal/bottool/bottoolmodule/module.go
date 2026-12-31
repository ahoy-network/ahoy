// Package bottoolmodule assembles the bottool domain.
package bottoolmodule

import (
	"log/slog"
	"net/url"

	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/bottool/adapters/bottoolhttp"
	"github.com/ahoy-network/ahoy/server/internal/bottool/adapters/bottooloauth"
	"github.com/ahoy-network/ahoy/server/internal/bottool/adapters/bottoolpg"
	"github.com/ahoy-network/ahoy/server/internal/bottool/bottoolsvc"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Deps are the module's dependencies.
type Deps struct {
	Pool       *pgxpool.Pool
	Tx         txn.Runner
	Events     event.Publisher
	Workspaces workspace.Queries
	Box        *secretbox.Box // seals the access of the bots
	PublicURL  string
	// Cookie seals what the browser of someone who signs in to a tool carries.
	Cookie *secretbox.Box
	Secure bool // cookies only go over https
	Log    *slog.Logger
}

// Module is the assembled domain.
type Module struct {
	Commands bottool.Commands
	Queries  bottool.Queries
	HTTP     *bottoolhttp.Handler
}

// New wires the module.
func New(d Deps) Module {
	svc := bottoolsvc.New(bottoolsvc.Deps{Repository: bottoolpg.New(d.Pool, d.Box), Workspaces: d.Workspaces, Tx: d.Tx, Events: d.Events, Doors: bottooloauth.New(here(d.PublicURL)), Redirect: d.PublicURL + bottoolhttp.Callback})
	return Module{Commands: svc, Queries: svc, HTTP: bottoolhttp.New(svc, svc, bottoolhttp.Options{PublicURL: d.PublicURL, Box: d.Cookie, Secure: d.Secure, Log: d.Log})}
}

// here says whether this Ahoy is only for the computer it runs in.
func here(public string) bool {
	at, err := url.Parse(public)
	return err == nil && at.Scheme == "http" && (at.Hostname() == "localhost" || at.Hostname() == "127.0.0.1")
}
