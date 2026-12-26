// Package bootstrap is the composition root: it reads configuration, builds
// every module and wires them together. Only cmd/ahoy-server imports it.
package bootstrap

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/auth/adapters/authhttp"
	"github.com/ahoy-network/ahoy/server/internal/auth/adapters/authiamkit"
	"github.com/ahoy-network/ahoy/server/internal/auth/authmodule"
	"github.com/ahoy-network/ahoy/server/internal/config"
	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/iam"
	"github.com/ahoy-network/ahoy/server/internal/iam/adapters/iamkitprov"
	"github.com/ahoy-network/ahoy/server/internal/iam/iammodule"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/platform"
	"github.com/ahoy-network/ahoy/server/internal/platform/platformmodule"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
	"github.com/ahoy-network/ahoy/server/internal/server"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacemodule"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Version is set at build time (-ldflags).
var Version = "dev"

// App is the assembled application.
type App struct {
	Fiber *fiber.App
	Pool  *pgxpool.Pool
	Log   *slog.Logger
	cfg   config.Config
}

// Close releases resources.
func (a *App) Close() { a.Pool.Close() }

// Shutdown stops the HTTP server gracefully.
func (a *App) Shutdown(ctx context.Context) error { return a.Fiber.ShutdownWithContext(ctx) }

// Listen blocks serving HTTP.
func (a *App) Listen() error {
	return a.Fiber.Listen(a.cfg.HTTPAddr, fiber.ListenConfig{DisableStartupMessage: true})
}

// Tenant is the single tenant of the community edition.
func Tenant(cfg config.Config) (platform.Tenant, error) {
	id, err := identity.ParseTenantID(cfg.TenantID)
	if err != nil {
		return platform.Tenant{}, errx.Validation("AHOY_TENANT_ID must be a UUID")
	}
	return platform.Tenant{ID: id, Name: cfg.IAM.OrganizationName}, nil
}

// Spec is what Ahoy needs registered in iamkit, derived from config and the
// permission catalog.
func Spec(cfg config.Config) iam.Spec {
	return iam.Spec{
		Project: cfg.IAM.ProjectName, Environment: cfg.IAM.EnvironmentName, Organization: cfg.IAM.OrganizationName,
		Application: "Ahoy", Audience: cfg.IAM.Audience, ResourceName: "Ahoy API",
		RedirectURIs:           []string{cfg.RedirectURI()},
		PostLogoutRedirectURIs: []string{cfg.PublicURL + "/login"},
		AllowedOrigins:         cfg.AllowedOrigins(),
		Permissions:            permission.Catalog(),
		Roles:                  permission.Roles(),
		OwnerEmail:             cfg.IAM.OwnerEmail, OwnerPassword: cfg.IAM.OwnerPassword, OwnerName: "Owner",
	}
}

// managementKey reads the key from the file (JSON as written by
// `iamkit bootstrap --output`) or the plain variable.
func managementKey(cfg config.Config) (string, error) {
	if cfg.IAM.ManagementKeyFile != "" {
		raw, err := os.ReadFile(cfg.IAM.ManagementKeyFile)
		if err != nil {
			return "", errx.Wrap(err, "read management key file", errx.TypeValidation)
		}
		var f struct {
			Key string `json:"management_key"`
		}
		if err := json.Unmarshal(raw, &f); err != nil || f.Key == "" {
			return "", errx.Validation("management key file must be JSON with a management_key field")
		}
		return f.Key, nil
	}
	return cfg.IAM.ManagementKey, nil
}

// Provision runs the idempotent iamkit bootstrap and stores its result.
func Provision(ctx context.Context, cfg config.Config, pool *pgxpool.Pool, log *slog.Logger) (iam.Result, error) {
	if err := cfg.ValidateProvision(); err != nil {
		return iam.Result{}, err
	}
	key, err := managementKey(cfg)
	if err != nil {
		return iam.Result{}, err
	}
	tenant, err := Tenant(cfg)
	if err != nil {
		return iam.Result{}, err
	}
	mod := iammodule.New(iammodule.Deps{Pool: pool, Provisioner: iamkitprov.New(cfg.IAM.URL, key), Log: log})
	return mod.Commands.Provision(ctx, tenant.ID, Spec(cfg))
}

// Provisioned returns the result stored by an earlier Provision, or NotFound.
func Provisioned(ctx context.Context, cfg config.Config, pool *pgxpool.Pool, log *slog.Logger) (iam.Result, error) {
	tenant, err := Tenant(cfg)
	if err != nil {
		return iam.Result{}, err
	}
	return iammodule.New(iammodule.Deps{Pool: pool, Log: log}).Queries.Provisioned(ctx, tenant.ID)
}

// iamBoundaries combines explicit config with the provisioning result; an
// explicitly configured id wins.
func iamBoundaries(cfg config.Config, r iam.Result) authiamkit.Boundaries {
	pick := func(explicit, stored string) string {
		if explicit != "" {
			return explicit
		}
		return stored
	}
	return authiamkit.Boundaries{
		URL: cfg.IAM.URL, PublicURL: cfg.IAM.PublicURL, Issuer: cfg.IAM.Issuer, Audience: cfg.IAM.Audience,
		EnvironmentID:  pick(cfg.IAM.EnvironmentID, r.EnvironmentID),
		OrganizationID: pick(cfg.IAM.OrganizationID, r.OrganizationID),
		ApplicationID:  pick(cfg.IAM.Application, r.ApplicationID),
		ResourceID:     pick(cfg.IAM.ResourceID, r.ResourceID),
		ClientID:       pick(cfg.IAM.ClientID, r.ClientID),
		RedirectURI:    cfg.RedirectURI(),
	}
}

// New builds the application: database, migrations, optional provisioning,
// every module and the HTTP app.
func New(ctx context.Context, cfg config.Config, log *slog.Logger) (*App, error) {
	if err := cfg.ValidateServer(); err != nil {
		return nil, err
	}
	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			pool.Close()
		}
	}()
	if cfg.AutoMigrate {
		n, err := database.Migrate(ctx, pool)
		if err != nil {
			return nil, err
		}
		log.Info("database migrated", "applied", n)
	}

	tenant, err := Tenant(cfg)
	if err != nil {
		return nil, err
	}
	var result iam.Result
	if cfg.IAM.AutoProvision {
		if result, err = Provision(ctx, cfg, pool, log); err != nil {
			return nil, err
		}
	} else {
		stored := iammodule.New(iammodule.Deps{Pool: pool, Log: log}).Queries
		if r, err := stored.Provisioned(ctx, tenant.ID); err == nil {
			result = r
		}
	}
	bounds := iamBoundaries(cfg, result)
	if err := bounds.Validate(); err != nil {
		return nil, errx.Wrap(err, "identity provider is not provisioned; run `ahoy-server bootstrap` or set AHOY_IAMKIT_AUTO_PROVISION=true", errx.TypeValidation)
	}

	hc := &http.Client{Timeout: 10 * time.Second}
	provider, err := authiamkit.NewProvider(bounds, hc)
	if err != nil {
		return nil, err
	}
	var verifier *authiamkit.Verifier
	if cfg.IAM.Validation == "introspect" {
		verifier, err = authiamkit.NewIntrospectVerifier(bounds, hc)
	} else {
		verifier, err = authiamkit.NewJWKSVerifier(bounds, hc)
	}
	if err != nil {
		return nil, err
	}
	box, err := secretbox.New(cfg.SessionSecret)
	if err != nil {
		return nil, err
	}

	plat := platformmodule.New(tenant)
	authMod := authmodule.New(authmodule.Deps{
		Pool: pool, Provider: provider, Verifier: verifier, Authorizer: authiamkit.Authorizer{},
		Tenants: plat.Tenants, Box: box, Log: log, SessionTTL: cfg.SessionTTL, PostLogoutURL: cfg.PublicURL + "/login",
		HTTP: authhttp.Options{
			PublicURL: cfg.PublicURL, AllowedOrigins: cfg.AllowedOrigins(), CookieSecure: cfg.CookieSecure(), Edition: plat.Edition,
		},
	})
	wsMod := workspacemodule.New(workspacemodule.Deps{Pool: pool, Plans: plat.Plans})

	app := server.New(server.Deps{
		Log: log, Auth: authMod.HTTP, DB: pool, AllowedOrigins: cfg.AllowedOrigins(), Version: Version,
		Domains: []server.Registrar{wsMod.HTTP},
	})
	ok = true
	return &App{Fiber: app, Pool: pool, Log: log, cfg: cfg}, nil
}

// Describe is a one-line summary for startup logs.
func Describe(cfg config.Config) string { return fmt.Sprintf("ahoy %s %s", Version, cfg) }
