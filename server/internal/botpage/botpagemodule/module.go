// Package botpagemodule wires the BotPages domain.
package botpagemodule

import (
	"log/slog"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/botpage/adapters/botpagehttp"
	"github.com/ahoy-network/ahoy/server/internal/botpage/adapters/botpageweb"
	"github.com/ahoy-network/ahoy/server/internal/botpage/botpagesvc"
	"github.com/ahoy-network/ahoy/server/internal/botrun"
	"github.com/ahoy-network/ahoy/server/internal/panel"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
)

// Deps are what the module needs. The box seals nothing else.
type Deps struct {
	Packages botpack.Queries
	Programs botpack.Programs
	Panels   panel.Queries
	Line     botrun.Line
	Site     botpack.Site
	Home     string // the address of Ahoy
	Box      *secretbox.Box
	Log      *slog.Logger
}

// Module is the wired domain. Web serves the pages themselves.
type Module struct {
	HTTP *botpagehttp.Handler
	Web  *botpageweb.Handler
}

// New wires the domain.
func New(d Deps) Module {
	svc := botpagesvc.New(d.Packages, d.Programs, d.Panels, d.Site, d.Box)
	return Module{HTTP: botpagehttp.New(svc), Web: botpageweb.New(svc, svc, d.Line, d.Site, d.Home, d.Log)}
}
