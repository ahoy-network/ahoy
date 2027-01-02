// Package bootstrap is the composition root: it reads configuration, builds
// every module and wires them together. Only cmd/ahoy-server imports it.
package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Abraxas-365/iamkit/sdk/resourceserver"
	"github.com/ahoy-network/ahoy/server/internal/agentsession/agentsessionmodule"
	"github.com/ahoy-network/ahoy/server/internal/appearance/appearancemodule"
	"github.com/ahoy-network/ahoy/server/internal/audit/auditmodule"
	"github.com/ahoy-network/ahoy/server/internal/auth/adapters/authhttp"
	"github.com/ahoy-network/ahoy/server/internal/auth/adapters/authiamkit"
	"github.com/ahoy-network/ahoy/server/internal/auth/authmodule"
	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/botpack/adapters/botpackprograms"
	"github.com/ahoy-network/ahoy/server/internal/botpack/botpackmodule"
	"github.com/ahoy-network/ahoy/server/internal/botpage/botpagemodule"
	"github.com/ahoy-network/ahoy/server/internal/botrun/adapters/botrunkeys"
	"github.com/ahoy-network/ahoy/server/internal/botrun/botrunmodule"
	"github.com/ahoy-network/ahoy/server/internal/bottool/bottoolmodule"
	"github.com/ahoy-network/ahoy/server/internal/botturn/botturnmodule"
	"github.com/ahoy-network/ahoy/server/internal/config"
	"github.com/ahoy-network/ahoy/server/internal/connectedapp/adapters/connectedappiamkit"
	"github.com/ahoy-network/ahoy/server/internal/connectedapp/connectedappmodule"
	"github.com/ahoy-network/ahoy/server/internal/contextdoc/contextdocmodule"
	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/draft/draftmodule"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/event/eventpg"
	"github.com/ahoy-network/ahoy/server/internal/file/filemodule"
	"github.com/ahoy-network/ahoy/server/internal/gateway/adapters/gatewaymcp"
	"github.com/ahoy-network/ahoy/server/internal/gateway/gatewaymodule"
	"github.com/ahoy-network/ahoy/server/internal/iam"
	"github.com/ahoy-network/ahoy/server/internal/iam/adapters/iamkitprov"
	"github.com/ahoy-network/ahoy/server/internal/iam/iammodule"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/inbox/inboxmodule"
	"github.com/ahoy-network/ahoy/server/internal/live/livemodule"
	"github.com/ahoy-network/ahoy/server/internal/machine/machinemodule"
	"github.com/ahoy-network/ahoy/server/internal/message/messagemodule"
	"github.com/ahoy-network/ahoy/server/internal/notice/noticemodule"
	"github.com/ahoy-network/ahoy/server/internal/panel/panelmodule"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/person/adapters/personhttp"
	"github.com/ahoy-network/ahoy/server/internal/person/personmodule"
	"github.com/ahoy-network/ahoy/server/internal/picture/picturemodule"
	"github.com/ahoy-network/ahoy/server/internal/platform"
	"github.com/ahoy-network/ahoy/server/internal/platform/platformmodule"
	"github.com/ahoy-network/ahoy/server/internal/push/pushmodule"
	"github.com/ahoy-network/ahoy/server/internal/room/roommodule"
	"github.com/ahoy-network/ahoy/server/internal/schedule/schedulemodule"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
	"github.com/ahoy-network/ahoy/server/internal/server"
	"github.com/ahoy-network/ahoy/server/internal/server/plugins"
	"github.com/ahoy-network/ahoy/server/internal/sessionview/sessionviewmodule"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teamiamkit"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teampg"
	"github.com/ahoy-network/ahoy/server/internal/team/teammodule"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacehttp"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacemodule"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey/workspacekeymodule"
	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/adaptor"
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
	pages *http.Server // of the bots; nil without an address for them

	stopEvents  func()
	stopStreams func()
}

// Close stops delivering events and releases resources. A delivery cut short
// is rolled back and runs again on the next start.
func (a *App) Close() {
	a.stopEvents()
	a.Pool.Close()
}

// Shutdown stops the HTTP server gracefully. Live streams would keep it
// waiting, so they end first.
func (a *App) Shutdown(ctx context.Context) error {
	a.stopStreams()
	if a.pages != nil {
		_ = a.pages.Close() // what a page has open may last for hours
	}
	return a.Fiber.ShutdownWithContext(ctx)
}

// Listen blocks serving HTTP.
func (a *App) Listen() error {
	if a.pages != nil {
		ln, err := net.Listen("tcp", a.pages.Addr)
		if err != nil {
			return err
		}
		go func() {
			if err := a.pages.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
				a.Log.Error("the pages of bots are no longer served", "err", err)
			}
		}()
	}
	return a.Fiber.Listen(a.cfg.HTTPAddr, fiber.ListenConfig{DisableStartupMessage: true})
}

// Tenant is the first team of this installation.
func Tenant(cfg config.Config) (platform.Tenant, error) {
	id, err := identity.ParseTenantID(cfg.TenantID)
	if err != nil {
		return platform.Tenant{}, errx.Validation("AHOY_TENANT_ID must be a UUID")
	}
	return platform.Tenant{ID: id, Name: cfg.IAM.OrganizationName}, nil
}

// Spec is what Ahoy needs registered in iamkit, derived from config and the
// permission catalog. It asks for a service account when the configuration
// brings none.
func Spec(cfg config.Config) iam.Spec {
	spec := iam.Spec{
		Project: cfg.IAM.ProjectName, Environment: cfg.IAM.EnvironmentName, Organization: cfg.IAM.OrganizationName,
		Application: "Ahoy", Audience: cfg.IAM.Audience, ResourceName: "Ahoy API",
		RedirectURIs:           []string{cfg.RedirectURI()},
		PostLogoutRedirectURIs: []string{cfg.PublicURL + "/login"},
		AllowedOrigins:         cfg.AllowedOrigins(),
		Permissions:            permission.Catalog(),
		Roles:                  permission.Roles(),
		Brand:                  iam.NewBrand(cfg.PublicURL),
		OwnerEmail:             cfg.IAM.OwnerEmail, OwnerPassword: cfg.IAM.OwnerPassword, OwnerName: "Owner",
	}
	if !cfg.HasServiceAccount() {
		spec.ServiceAccount = &iam.ServiceAccountSpec{Name: "Ahoy server", Permissions: teamiamkit.Permissions()}
	}
	if address := appsAddress(cfg); address != "" {
		spec.Apps = &iam.AppsSpec{Audience: address, Name: "Ahoy", Clients: []string{"claude", "claude_code", "chatgpt", "codex"}, Idle: appsIdle, Lifetime: appsLifetime}
	}
	return spec
}

// An app that is used stays connected for a year. What the person may do is
// asked on each call, and they may disconnect it at any time.
const (
	appsIdle     = 30 * 24 * time.Hour
	appsLifetime = 365 * 24 * time.Hour
)

// appsAddress is what people give to an app such as Claude, or empty when this
// installation is at an address no app may use: one without https.
func appsAddress(cfg config.Config) string {
	address, err := resourceserver.CanonicalResource(cfg.PublicURL + "/mcp")
	if err != nil {
		return ""
	}
	return address
}

// appVerifier checks the tokens of apps. It is nil while iamkit does not offer
// this address to them.
func appVerifier(cfg config.Config, b authiamkit.Boundaries, r iam.Result, hc *http.Client, log *slog.Logger) (*connectedappiamkit.Verifier, error) {
	if address := appsAddress(cfg); address == "" || r.Apps.Audience != address {
		log.Warn("no app can sign in: it needs an https address and `ahoy-server bootstrap`", "address", cfg.PublicURL+"/mcp", "registered", r.Apps.Audience)
		return nil, nil
	}
	return connectedappiamkit.New(connectedappiamkit.Options{
		URL: b.URL, Issuer: b.Issuer, Environment: b.EnvironmentID, Address: r.Apps.Audience, Permission: r.Apps.Permission, HTTP: hc,
	})
}

// serviceAccountSecret prefers the configured account to the provisioned one.
// Empty means there is none.
func serviceAccountSecret(cfg config.Config, r iam.Result) (string, error) {
	if cfg.IAM.ServiceAccountSecretFile != "" {
		raw, err := os.ReadFile(cfg.IAM.ServiceAccountSecretFile)
		if err != nil {
			return "", errx.Wrap(err, "read service account secret file", errx.TypeValidation)
		}
		return strings.TrimSpace(string(raw)), nil
	}
	if cfg.IAM.ServiceAccountSecret != "" {
		return cfg.IAM.ServiceAccountSecret, nil
	}
	return r.ServiceAccount.Secret, nil
}

// Team returns the directory of who is in each team, as iamkit knows it.
func Team(cfg config.Config, r iam.Result, teams teamiamkit.Teams, hc *http.Client) (*teamiamkit.Directory, error) {
	secret, err := serviceAccountSecret(cfg, r)
	if err != nil {
		return nil, err
	}
	b := iamBoundaries(cfg, r)
	return teamiamkit.New(teamiamkit.Options{
		URL: b.URL, Secret: secret, Environment: b.EnvironmentID,
		Resource: b.ResourceID, Teams: teams, Roles: r.Roles, AppsRole: r.Apps.RoleID, HTTP: hc,
	}), nil
}

// provisioning wires the iam module. A nil box, without a valid session
// secret, leaves the service account's secret unread.
func provisioning(cfg config.Config, pool *pgxpool.Pool, p iam.Provisioner, log *slog.Logger) iammodule.Module {
	box, err := secretbox.New(cfg.SessionSecret)
	if err != nil {
		box = nil
	}
	return iammodule.New(iammodule.Deps{Pool: pool, Box: box, Provisioner: p, Log: log})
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
	mod := provisioning(cfg, pool, iamkitprov.New(cfg.IAM.URL, key), log)
	return mod.Commands.Provision(ctx, tenant.ID, Spec(cfg))
}

// Provisioned returns the result stored by an earlier Provision. It is NotFound
// when there is none, and an error when it registered another permission catalog
// than this version's.
func Provisioned(ctx context.Context, cfg config.Config, pool *pgxpool.Pool, log *slog.Logger) (iam.Result, error) {
	tenant, err := Tenant(cfg)
	if err != nil {
		return iam.Result{}, err
	}
	result, err := provisioning(cfg, pool, nil, log).Queries.Provisioned(ctx, tenant.ID)
	if err != nil {
		return iam.Result{}, err
	}
	return result, result.CheckCatalog(Spec(cfg))
}

func isNotFound(err error) bool {
	var ex *errx.Error
	return errx.As(err, &ex) && ex.Type == errx.TypeNotFound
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
		result, err = Provision(ctx, cfg, pool, log)
	} else if result, err = Provisioned(ctx, cfg, pool, log); isNotFound(err) {
		err = nil // the ids may come from the configuration; Validate decides
	}
	if err != nil {
		return nil, err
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
	// A key of its own, so that nothing else this server seals reads as a pass.
	passes, err := secretbox.New("wake pass:" + cfg.SessionSecret)
	if err != nil {
		return nil, err
	}

	// Another for the secrets of bots, for the same reason.
	botSecrets, err := secretbox.New("bot secrets:" + cfg.SessionSecret)
	if err != nil {
		return nil, err
	}
	signKeys, err := secretbox.New("connector keys:" + cfg.SessionSecret)
	if err != nil {
		return nil, err
	}
	pagePasses, err := secretbox.New("bot pages:" + cfg.SessionSecret)
	if err != nil {
		return nil, err
	}
	site, err := botpack.NewSite(cfg.PagesURL)
	if err != nil {
		return nil, err
	}

	tx := database.NewRunner(pool)
	bus := &event.Bus{}
	events := eventpg.NewPublisher(bus)
	registry := teampg.New(pool)
	directory, err := Team(cfg, result, registry, hc)
	if err != nil {
		return nil, err
	}
	founders := platformmodule.Founders(tenant.ID, directory)
	teamMod := teammodule.New(teammodule.Deps{
		Store: registry, Directory: directory, Enrollment: directory, Recruitment: directory, Founders: founders, Tx: tx, Events: events, First: tenant.ID,
	})
	organization, err := identity.ParseOrganizationID(bounds.OrganizationID)
	if err != nil {
		return nil, errx.Wrap(err, "the organization id of iamkit is not valid", errx.TypeValidation)
	}
	if _, err := teamMod.Commands.Ensure(ctx, team.Team{
		Tenant: tenant.ID, Organization: organization, Name: tenant.Name, CreatedAt: time.Now().UTC(),
	}); err != nil {
		return nil, err
	}
	plat := platformmodule.New(teamMod.Tenants, founders)
	authMod := authmodule.New(authmodule.Deps{
		Pool: pool, Tx: tx, Events: events, Provider: provider, Verifier: verifier, Authorizer: authiamkit.Authorizer{},
		Tenants: plat.Tenants, Places: teamMod.Places, Teams: teamMod.Commands, Joining: teamMod.Joining, Box: box, Log: log, SessionTTL: cfg.SessionTTL, PostLogoutURL: cfg.PublicURL + "/login",
		HTTP: authhttp.Options{
			PublicURL: cfg.PublicURL, AllowedOrigins: cfg.AllowedOrigins(), CookieSecure: cfg.CookieSecure(), Edition: plat.Edition,
		},
	})
	wsMod := workspacemodule.New(workspacemodule.Deps{Pool: pool, Tx: tx, Events: events, Plans: plat.Plans, Team: teamMod.Queries})
	personMod := personmodule.New(personmodule.Deps{Pool: pool, Tx: tx, Events: events})
	roomMod := roommodule.New(roommodule.Deps{
		Pool: pool, Tx: tx, Events: events, Plans: plat.Plans, People: personMod.Queries, Workspaces: wsMod.Queries,
		Team: teamMod.Queries, Guests: teamMod.Guests, Invitations: teamMod.Invitations,
	})
	pictureMod := picturemodule.New(picturemodule.Deps{Pool: pool, Tx: tx, Events: events, Workspaces: wsMod.Queries, Rooms: roomMod.Queries})
	fileMod, err := filemodule.New(filemodule.Deps{Pool: pool, Tx: tx, Events: events, Dir: cfg.FilesDir})
	if err != nil {
		return nil, err
	}
	messageMod := messagemodule.New(messagemodule.Deps{Pool: pool, Tx: tx, Events: events, Rooms: roomMod.Queries, Files: fileMod.Queries, Sending: fileMod.Commands})
	noticeMod := noticemodule.New(noticemodule.Deps{
		Pool: pool, Tx: tx, Events: events, Rooms: roomMod.Queries, Messages: messageMod.Commands, Said: messageMod.Queries, Files: fileMod.Commands, Places: teamMod.Places, PublicURL: cfg.PublicURL,
		Box: signKeys,
	})
	programs := botpackprograms.New(wsMod.Queries, noticeMod.Programs)
	packMod := botpackmodule.New(botpackmodule.Deps{Pool: pool, Tx: tx, Events: events, Programs: programs, Site: site, Box: botSecrets})
	toolMod := bottoolmodule.New(bottoolmodule.Deps{Pool: pool, Tx: tx, Events: events, Workspaces: wsMod.Queries, Box: botSecrets, PublicURL: cfg.PublicURL, Cookie: box, Secure: cfg.CookieSecure(), Log: log})
	turnMod := botturnmodule.New(botturnmodule.Deps{Pool: pool, Tx: tx, Events: events, Packages: packMod.Queries, Workspaces: wsMod.Queries})
	panelMod := panelmodule.New(panelmodule.Deps{
		Pool: pool, Tx: tx, Events: events, Rooms: roomMod.Queries, Guests: teamMod.Guests, Places: teamMod.Places, Connectors: noticeMod.Programs, Packages: packMod.Queries, Site: site,
	})
	scheduleMod := schedulemodule.New(schedulemodule.Deps{
		Pool: pool, Tx: tx, Events: events, Rooms: roomMod.Queries, Messages: messageMod.Commands, Places: teamMod.Places, Log: log,
	})
	inboxMod := inboxmodule.New(inboxmodule.Deps{
		Pool: pool, Tx: tx, Events: events, Messages: messageMod.Queries, Rooms: roomMod.Queries, Workspaces: wsMod.Queries, Notices: noticeMod.Queries,
	})
	draftMod := draftmodule.New(draftmodule.Deps{
		Pool: pool, Tx: tx, Events: events, Messages: messageMod.Queries, Posting: messageMod.Commands, Rooms: roomMod.Queries, Workspaces: wsMod.Queries,
		Files: fileMod.Queries, Sending: fileMod.Commands,
	})
	contextMod := contextdocmodule.New(contextdocmodule.Deps{Pool: pool, Tx: tx, Events: events, Rooms: roomMod.Queries})
	waits := pending{places: teamMod.Places, messages: messageMod.Queries, drafts: draftMod.Queries, inboxes: inboxMod.Queries, contexts: contextMod.Queries, calls: noticeMod.Queries, tools: toolMod.Queries, turns: turnMod.Queries, inviting: teamMod.Inviting}
	pushMod, err := pushmodule.New(pushmodule.Deps{
		Pool: pool, Tx: tx, Events: events, Box: box, Secret: cfg.SessionSecret, PublicURL: cfg.PublicURL, Rooms: roomMod.Queries, Messages: messageMod.Queries,
		Drafts: draftMod.Queries, Inboxes: inboxMod.Queries, Contexts: contextMod.Queries, Calls: noticeMod.Queries, Tools: toolMod.Queries, Turns: turnMod.Queries, Places: teamMod.Places, Pending: waits, Log: log,
	})
	if err != nil {
		return nil, err
	}
	keyMod := workspacekeymodule.New(workspacekeymodule.Deps{Pool: pool, Tx: tx, Events: events, Workspaces: wsMod.Queries})
	machineMod := machinemodule.New(machinemodule.Deps{Pool: pool, Tx: tx, Events: events, SignIns: authMod.Commands, People: personMod.Queries, Places: teamMod.Places})
	appDeps := connectedappmodule.Deps{Pool: pool, Tx: tx, Events: events, Tenants: teamMod.Tenants, Members: teamMod.Places, Enrollment: directory}
	var signIn gatewaymcp.SignIn
	var appSignIn fiber.Handler
	appTokens, err := appVerifier(cfg, bounds, result, hc, log)
	if err != nil {
		return nil, err
	}
	if appTokens != nil {
		appDeps.Verifier, appDeps.Address = appTokens, result.Apps.Audience
		signIn = gatewaymcp.SignIn{Metadata: appTokens.MetadataURL(), Scope: result.Apps.Permission}
		appSignIn = adaptor.HTTPHandler(appTokens.Metadata())
	}
	appMod := connectedappmodule.New(appDeps)
	sessionMod := agentsessionmodule.New(agentsessionmodule.Deps{Pool: pool, Tx: tx, Events: events, Workspaces: wsMod.Queries})
	liveMod := livemodule.New(livemodule.Deps{Pool: pool, Rooms: roomMod.Queries, Guests: teamMod.Guests, People: personMod.Commands, Log: log})
	runMod := botrunmodule.New(botrunmodule.Deps{
		Pool: pool, Tx: tx, Events: events, Programs: programs, Packages: packMod.Queries, Site: site, Keys: botrunkeys.New(keyMod.Commands, noticeMod.Programs), Notices: liveMod.Commands,
	})
	pageMod := botpagemodule.New(botpagemodule.Deps{Packages: packMod.Queries, Programs: programs, Panels: panelMod.Queries, Line: runMod.Line, Site: site, Home: cfg.PublicURL, Box: pagePasses, Log: log})
	viewMod := sessionviewmodule.New(sessionviewmodule.Deps{Workspaces: wsMod.Queries})
	gatewayMod := gatewaymodule.New(gatewaymodule.Deps{
		Places: teamMod.Places, Sessions: sessionMod.Commands, Presence: sessionMod.Queries, Keys: keyMod.Commands, Machines: machineMod.Commands, Limits: machineMod.Queries, Apps: appMod.Commands, SignIn: signIn, Workspaces: wsMod.Queries, Creating: wsMod.Commands, People: personMod.Queries, Rooms: roomMod.Queries,
		DMs: roomMod.Agents, Messages: messageMod.Queries, Posting: messageMod.Commands, Inbox: inboxMod.Agent.Queries, InboxCommands: inboxMod.Agent.Commands,
		Drafts: draftMod.Agent.Queries, Drafting: draftMod.Agent.Commands, Uploading: fileMod.Commands, Connectors: noticeMod.Agent,
		Contexts: contextMod.Queries, Writing: contextMod.Commands, Live: liveMod.Queries, Notices: liveMod.Commands, Watching: viewMod.Queries, Showing: viewMod.Commands, Kits: toolMod.Queries, Trying: toolMod.Commands, Turning: turnMod.Commands, Passes: passes, Log: log,
	})
	auditMod := auditmodule.New(auditmodule.Deps{Pool: pool})
	subscribe(bus, reactors{
		people: personMod.Commands, trail: auditMod.Commands, rooms: roomMod.Commands, seen: roomMod.Queries, inboxes: inboxMod.Commands, sessions: sessionMod.Commands,
		keys: keyMod.Commands, apps: appMod.Commands, connected: appMod.Queries, machines: machineMod.Queries, contexts: contextMod.Commands, notices: liveMod.Commands, workspaces: wsMod.Queries, agents: wsMod.Commands,
		pictures: pictureMod.Commands, drafts: draftMod.Commands, files: fileMod.Commands, teams: teamMod.Commands, places: teamMod.Places, joining: teamMod.Joining, pushes: pushMod.Commands, packs: packMod.Commands, runs: runMod.Commands, sources: noticeMod.Commands, panels: panelMod.Commands, tools: toolMod.Commands, turns: turnMod.Commands,
		erase: func(ctx context.Context, tenant identity.TenantID) error {
			return database.Erase(ctx, pool, tenant, kept...)
		},
	})

	logo := teamLogo(pictureMod.Queries)
	teamMod.HTTP.WithLogo(logo)
	harnesses, err := plugins.Repo(cfg.PublicURL)
	if err != nil {
		return nil, err
	}
	app := server.New(server.Deps{
		Log: log, Auth: authMod.HTTP, DB: pool, AllowedOrigins: cfg.AllowedOrigins(), Version: Version, Agents: gatewayMod.MCP.Handle(), Hooks: noticeMod.HTTP.Receive, AppSignIn: appSignIn, Plugins: harnesses, PublicURL: cfg.PublicURL,
		Runner:  runMod.HTTP,
		Connect: noticeMod.HTTP,
		Domains: []server.Registrar{teamMod.HTTP, wsMod.HTTP, workspacehttp.NewDirectory(wsMod.Queries, sessionMod.Queries, roomMod.Queries), personMod.HTTP, personhttp.NewDirectory(personMod.Queries, roomMod.Queries), pictureMod.HTTP, roomMod.HTTP, messageMod.HTTP, noticeMod.HTTP, scheduleMod.HTTP, packMod.HTTP, runMod.HTTP, panelMod.HTTP, toolMod.HTTP, turnMod.HTTP, pageMod.HTTP, fileMod.HTTP, inboxMod.HTTP, draftMod.HTTP, contextMod.HTTP, keyMod.HTTP, machineMod.HTTP, appMod.HTTP, sessionMod.HTTP, liveMod.HTTP, viewMod.HTTP, pushMod.HTTP, appearancemodule.New(pool).HTTP},
		Glance:  glance(waits, pictureMod.Queries),
		Logo:    logo,
		Public:  []server.PublicRegistrar{teamMod.HTTP, machineMod.HTTP, toolMod.HTTP},
	})
	ok = true

	dctx, stop := context.WithCancel(context.WithoutCancel(ctx))
	var running sync.WaitGroup
	running.Go(func() { eventpg.NewDispatcher(pool, bus, log).Run(dctx) })
	running.Go(func() { liveMod.Listen(dctx) })
	running.Go(func() { scheduleMod.Run(dctx) })
	running.Go(func() { pushMod.Run(dctx) })
	var pages *http.Server
	if site.Has() {
		pages = &http.Server{Addr: cfg.PagesAddr, Handler: pageMod.Web, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute, ErrorLog: slog.NewLogLogger(log.Handler(), slog.LevelDebug)}
	}
	return &App{
		Fiber: app, pages: pages, Pool: pool, Log: log, cfg: cfg,
		stopEvents: func() { stop(); running.Wait() }, stopStreams: func() { liveMod.Stop(); viewMod.Stop(); runMod.Line.Stop() },
	}, nil
}

// Describe is a one-line summary for startup logs.
func Describe(cfg config.Config) string { return fmt.Sprintf("ahoy %s %s", Version, cfg) }
