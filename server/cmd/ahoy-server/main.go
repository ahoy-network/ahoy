// Command ahoy-server runs the Ahoy backend.
//
//	ahoy-server [serve]   run the HTTP server (default)
//	ahoy-server migrate   apply database migrations and exit
//	ahoy-server bootstrap [--soft]
//	                      provision iamkit (idempotent) and exit; --soft keeps
//	                      an earlier result when iamkit cannot be provisioned now
//	                      (e.g. the management key was revoked), unless the
//	                      permission catalog changed since
//	ahoy-server version
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"slices"
	"syscall"

	"github.com/ahoy-network/ahoy/server/internal/bootstrap"
	"github.com/ahoy-network/ahoy/server/internal/config"
	"github.com/ahoy-network/ahoy/server/internal/database"
)

func main() {
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	if cmd == "version" {
		fmt.Println(bootstrap.Version)
		return
	}
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(2)
	}
	log := newLogger(cfg)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, cmd, cfg, log); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func newLogger(cfg config.Config) *slog.Logger {
	var level slog.Level
	_ = level.UnmarshalText([]byte(cfg.LogLevel))
	opts := &slog.HandlerOptions{Level: level}
	if cfg.LogFormat == "json" {
		return slog.New(slog.NewJSONHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stdout, opts))
}

func run(ctx context.Context, cmd string, cfg config.Config, log *slog.Logger) error {
	switch cmd {
	case "serve":
		return serve(ctx, cfg, log)
	case "migrate":
		if err := cfg.ValidateDatabase(); err != nil {
			return err
		}
		pool, err := database.Open(ctx, cfg.DatabaseURL)
		if err != nil {
			return err
		}
		defer pool.Close()
		n, err := database.Migrate(ctx, pool)
		if err != nil {
			return err
		}
		v, _ := database.Version(ctx, pool)
		log.Info("migrations applied", "applied", n, "version", v)
		return nil
	case "bootstrap":
		if err := cfg.ValidateDatabase(); err != nil {
			return err
		}
		pool, err := database.Open(ctx, cfg.DatabaseURL)
		if err != nil {
			return err
		}
		defer pool.Close()
		if _, err := database.Migrate(ctx, pool); err != nil {
			return err
		}
		res, err := bootstrap.Provision(ctx, cfg, pool, log)
		if err != nil {
			if !slices.Contains(os.Args[2:], "--soft") {
				return err
			}
			prev, perr := bootstrap.Provisioned(ctx, cfg, pool, log)
			if perr != nil {
				return fmt.Errorf("%w; the previous result cannot be used either: %w", err, perr)
			}
			log.Warn("provisioning skipped, keeping the previous result", "err", err)
			res = prev
		}
		fmt.Printf("AHOY_IAMKIT_ENVIRONMENT_ID=%s\nAHOY_IAMKIT_ORGANIZATION_ID=%s\nAHOY_IAMKIT_APPLICATION_ID=%s\nAHOY_IAMKIT_RESOURCE_ID=%s\nAHOY_IAMKIT_CLIENT_ID=%s\n",
			res.EnvironmentID, res.OrganizationID, res.ApplicationID, res.ResourceID, res.ClientID)
		return nil
	default:
		return fmt.Errorf("unknown command %q (serve, migrate, bootstrap, version)", cmd)
	}
}

func serve(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	app, err := bootstrap.New(ctx, cfg, log)
	if err != nil {
		return err
	}
	defer app.Close()
	log.Info("starting", "config", bootstrap.Describe(cfg))

	errc := make(chan error, 1)
	go func() { errc <- app.Listen() }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	sctx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := app.Shutdown(sctx); err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}
