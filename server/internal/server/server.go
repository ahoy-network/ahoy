// Package server is the composition root of the HTTP app: it builds the Fiber
// instance (request IDs, recovery, access log, CORS, the single error
// handler), mounts health probes, the auth flow, the authenticated /api/v1
// router. The SPA is served by nginx (deploy/), never by this process.
package server

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/auth/adapters/authhttp"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/adaptor"
	"github.com/gofiber/fiber/v3/middleware/cors"
	"github.com/gofiber/fiber/v3/middleware/recover"
	"github.com/gofiber/fiber/v3/middleware/requestid"
)

// Pinger reports readiness of a dependency.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Registrar mounts a domain's authenticated routes.
type Registrar interface {
	Register(r fiber.Router, guard httpx.Guard)
}

// PublicRegistrar mounts routes for someone without a session, under /auth.
type PublicRegistrar interface {
	RegisterPublic(r fiber.Router)
}

// RunnerRegistrar mounts the routes of the runner of the bots.
type RunnerRegistrar interface {
	RegisterRunner(r fiber.Router)
}

// ConnectRegistrar mounts the routes of the apps that bring messages from
// outside.
type ConnectRegistrar interface {
	RegisterConnect(r fiber.Router)
}

// Deps are what the app needs.
type Deps struct {
	Log     *slog.Logger
	Auth    *authhttp.Handler
	Glance  authhttp.Glancer
	Logo    team.Logo
	Domains []Registrar
	Public  []PublicRegistrar
	// Agents serves /mcp and what is under it. It checks its own credentials, so it sits outside
	// the session and token the API asks for. Nil serves none.
	Agents fiber.Handler
	// Hooks takes what other systems send to httpx.Hooks + :secret, which is
	// their credential. Nil takes nothing.
	Hooks fiber.Handler
	// Runner serves what the runner of the bots calls, under /runner. It checks
	// its own credential.
	Runner RunnerRegistrar
	// Connect serves what connectors call, under /connect/v1. Each shows its key.
	Connect ConnectRegistrar
	// AppSignIn serves the document that tells an app where to sign in to use
	// /mcp. Nil says that none may.
	AppSignIn fiber.Handler
	// Plugins is the git repository Claude Code and Codex install the plugins of
	// Ahoy from. Nil serves none.
	Plugins http.Handler
	// PublicURL is the address people reach this server at.
	PublicURL      string
	DB             Pinger
	AllowedOrigins []string
	Version        string
}

// New builds the Fiber app.
func New(d Deps) *fiber.App {
	app := fiber.New(fiber.Config{
		ErrorHandler: httpx.ErrorHandler(d.Log),
		// Without it c.Params/Query/Get return strings over buffers fasthttp
		// reuses for the next request: anything stored would change later.
		Immutable:    true,
		BodyLimit:    1 << 20,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	})

	app.Use(requestid.New())
	app.Use(recover.New())
	app.Use(accessLog(d.Log))
	app.Use(cors.New(cors.Config{
		AllowOrigins:     d.AllowedOrigins,
		AllowCredentials: true,
		AllowMethods:     []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Content-Type", "Authorization", "X-Request-ID"},
		ExposeHeaders:    []string{"X-Request-ID"},
		MaxAge:           600,
	}))

	app.Get("/healthz", func(c fiber.Ctx) error {
		return c.JSON(fiber.Map{"status": "ok", "version": d.Version})
	})
	app.Get("/readyz", func(c fiber.Ctx) error {
		ctx, cancel := context.WithTimeout(c.Context(), 2*time.Second)
		defer cancel()
		if err := d.DB.Ping(ctx); err != nil {
			d.Log.Warn("readiness check failed", "err", err)
			return errx.External("database unavailable")
		}
		return c.JSON(fiber.Map{"status": "ready"})
	})

	app.Get("/install.sh", install(d.PublicURL))
	app.Get("/install.ps1", installOnWindows(d.PublicURL))
	if d.Plugins != nil {
		app.Get("/plugins.git/info/refs", adaptor.HTTPHandler(d.Plugins))
		app.Post("/plugins.git/git-upload-pack", adaptor.HTTPHandler(d.Plugins))
	}
	app.Get("/connect.md", connect(d.PublicURL))

	if d.Hooks != nil {
		app.Post(httpx.Hooks+":secret", d.Hooks)
	}

	d.Auth.RegisterAuth(app)
	public := app.Group("/auth")
	for _, dom := range d.Public {
		dom.RegisterPublic(public)
	}
	if d.Agents != nil {
		app.All("/mcp", d.Agents)
		app.All("/mcp/wake", d.Agents)
		app.All("/mcp/answer", d.Agents)
		app.All("/mcp/activity", d.Agents)
		app.All("/mcp/session", d.Agents)
		app.All("/mcp/tools", d.Agents)
		app.All("/mcp/turn", d.Agents)
		app.All("/mcp/files", d.Agents)
		app.All("/mcp/files/:id", d.Agents)
	}

	if d.Connect != nil {
		d.Connect.RegisterConnect(app.Group("/connect/v1"))
	}
	if d.Runner != nil {
		d.Runner.RegisterRunner(app.Group("/runner"))
	}

	if d.AppSignIn != nil {
		for _, path := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp"} {
			app.All(path, d.AppSignIn)
		}
	}

	d.Auth.RegisterAccount(app, d.Glance, d.Logo)
	// The longer prefix goes first: the middleware of the other matches it too.
	for _, prefix := range []string{httpx.TeamAPI, httpx.API} {
		api := app.Group(prefix, d.Auth.Authenticate())
		d.Auth.RegisterAPI(api)
		for _, dom := range d.Domains {
			dom.Register(api, d.Auth.Guard())
		}
	}

	return app
}

// accessLog logs one structured line per request.
func accessLog(log *slog.Logger) fiber.Handler {
	return func(c fiber.Ctx) error {
		start := time.Now()
		err := c.Next()
		status := c.Response().StatusCode()
		if err != nil {
			status = statusOf(err)
		}
		level := slog.LevelInfo
		if status >= 500 {
			level = slog.LevelError
		}
		log.Log(c.Context(), level, "request", "method", c.Method(), "path", httpx.LogPath(c), "status", status,
			"duration_ms", time.Since(start).Milliseconds(), "request_id", requestid.FromContext(c))
		return err
	}
}

func statusOf(err error) int {
	var ex *errx.Error
	if errx.As(err, &ex) {
		return ex.HTTPStatus
	}
	var fe *fiber.Error
	if errx.As(err, &fe) {
		return fe.Code
	}
	return fiber.StatusInternalServerError
}
