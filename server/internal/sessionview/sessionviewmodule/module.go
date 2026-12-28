// Package sessionviewmodule assembles the sessionview domain.
package sessionviewmodule

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/sessionview"
	"github.com/ahoy-network/ahoy/server/internal/sessionview/adapters/sessionviewhttp"
	"github.com/ahoy-network/ahoy/server/internal/sessionview/sessionviewsvc"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

// goneWithin is how often a view is written to, which is how the server notices
// that the browser left. The program goes on sending until then.
const goneWithin = 3 * time.Second

// Deps are the module's dependencies.
type Deps struct {
	Workspaces workspace.Queries
}

// Module is the assembled domain.
type Module struct {
	Commands sessionview.Commands
	Queries  sessionview.Queries
	HTTP     *sessionviewhttp.Handler
	Stop     func() // ends every view; an HTTP shutdown waits for them
}

// New wires the module.
func New(d Deps) Module {
	svc := sessionviewsvc.New(d.Workspaces)
	return Module{Commands: svc, Queries: svc, HTTP: sessionviewhttp.New(svc, httpx.StreamOptions{Heartbeat: goneWithin}), Stop: svc.Stop}
}
