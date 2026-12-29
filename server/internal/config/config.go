// Package config loads Ahoy's configuration from environment variables.
// Every variable is prefixed AHOY_; it is a foundation package (no domain
// imports) and the only place that reads the environment.
package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
	"golang.org/x/net/publicsuffix"
)

// DefaultTenantID is the fixed tenant of the single-tenant (open core) build.
const DefaultTenantID = "00000000-0000-0000-0000-000000000001"

// Config is the full server configuration.
type Config struct {
	Env        string // dev | prod
	HTTPAddr   string
	PublicURL  string   // origin the browser uses for the app (cookies, OAuth redirect URIs)
	CORSOrigin []string // extra origins allowed by CORS (e.g. the Vite dev server)
	LogLevel   string
	LogFormat  string // text | json

	DatabaseURL string
	AutoMigrate bool

	// PagesURL is where the pages of bots are, with a * in place of each one:
	// https://*.bots.example.com. Empty when there are none. PagesAddr is where
	// they are served, apart from everything else.
	PagesURL  string
	PagesAddr string

	// FilesDir is where the files people and agents send are kept.
	FilesDir string

	SessionSecret string
	SessionTTL    time.Duration
	TenantID      string

	IAM IAM

	ShutdownTimeout time.Duration
}

// IAM is the iamkit integration config.
type IAM struct {
	URL       string // how the server reaches iamkit (http://iamkit:8080 in compose)
	PublicURL string // how the BROWSER reaches iamkit; also the token issuer
	Issuer    string // `iss` of tokens; defaults to PublicURL

	// Validation is "jwks" (offline, default) or "introspect" (online).
	Validation string

	ManagementKey     string
	ManagementKeyFile string // JSON file with {"management_key": "..."}; wins over ManagementKey
	AutoProvision     bool   // run the idempotent bootstrap at startup

	// ServiceAccountSecret (or its file, which wins) is the account the server
	// acts with. When neither is set, bootstrap creates one.
	ServiceAccountSecret     string
	ServiceAccountSecretFile string

	ProjectName      string
	EnvironmentName  string
	OrganizationName string

	// OwnerEmail/OwnerPassword optionally seed a first owner user (dev/demo).
	OwnerEmail    string
	OwnerPassword string

	// IDs: filled by provisioning, or set explicitly when provisioned elsewhere.
	EnvironmentID  string
	OrganizationID string
	Application    string
	ResourceID     string
	ClientID       string
	Audience       string
}

// Load reads the configuration from the process environment.
func Load() (Config, error) { return FromLookup(os.LookupEnv) }

// FromLookup is Load with an injectable environment (tests).
func FromLookup(lookup func(string) (string, bool)) (Config, error) {
	get := func(key, def string) string {
		if v, ok := lookup(key); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
		return def
	}
	var problems []string
	boolean := func(key string, def bool) bool {
		raw := get(key, "")
		if raw == "" {
			return def
		}
		b, err := strconv.ParseBool(raw)
		if err != nil {
			problems = append(problems, key+" must be a boolean")
			return def
		}
		return b
	}
	duration := func(key string, def time.Duration) time.Duration {
		raw := get(key, "")
		if raw == "" {
			return def
		}
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			problems = append(problems, key+" must be a positive duration like 30s")
			return def
		}
		return d
	}

	c := Config{
		Env:             get("AHOY_ENV", "dev"),
		HTTPAddr:        get("AHOY_HTTP_ADDR", ":8080"),
		PublicURL:       strings.TrimRight(get("AHOY_PUBLIC_URL", "http://localhost:5173"), "/"),
		LogLevel:        get("AHOY_LOG_LEVEL", "info"),
		LogFormat:       get("AHOY_LOG_FORMAT", "text"),
		DatabaseURL:     get("AHOY_DATABASE_URL", ""),
		AutoMigrate:     boolean("AHOY_AUTO_MIGRATE", true),
		PagesURL:        strings.TrimRight(get("AHOY_PAGES_URL", ""), "/"),
		PagesAddr:       get("AHOY_PAGES_ADDR", ":8090"),
		FilesDir:        get("AHOY_FILES_DIR", "data/files"),
		SessionSecret:   get("AHOY_SESSION_SECRET", ""),
		SessionTTL:      duration("AHOY_SESSION_TTL", 90*24*time.Hour),
		TenantID:        get("AHOY_TENANT_ID", DefaultTenantID),
		ShutdownTimeout: duration("AHOY_SHUTDOWN_TIMEOUT", 15*time.Second),
	}
	for _, o := range strings.Split(get("AHOY_CORS_ORIGINS", "http://localhost:5173"), ",") {
		if o = strings.TrimRight(strings.TrimSpace(o), "/"); o != "" {
			c.CORSOrigin = append(c.CORSOrigin, o)
		}
	}
	iamURL := strings.TrimRight(get("AHOY_IAMKIT_URL", "http://localhost:8081"), "/")
	c.IAM = IAM{
		URL:               iamURL,
		PublicURL:         strings.TrimRight(get("AHOY_IAMKIT_PUBLIC_URL", iamURL), "/"),
		Validation:        get("AHOY_IAMKIT_VALIDATION", "jwks"),
		ManagementKey:     get("AHOY_IAMKIT_MANAGEMENT_KEY", ""),
		ManagementKeyFile: get("AHOY_IAMKIT_MANAGEMENT_KEY_FILE", ""),
		AutoProvision:     boolean("AHOY_IAMKIT_AUTO_PROVISION", false),
		ProjectName:       get("AHOY_IAMKIT_PROJECT", "Ahoy"),
		EnvironmentName:   get("AHOY_IAMKIT_ENVIRONMENT", "Default"),
		OrganizationName:  get("AHOY_IAMKIT_ORGANIZATION", "Ahoy"),
		OwnerEmail:        get("AHOY_BOOTSTRAP_OWNER_EMAIL", ""),
		OwnerPassword:     get("AHOY_BOOTSTRAP_OWNER_PASSWORD", ""),
		EnvironmentID:     get("AHOY_IAMKIT_ENVIRONMENT_ID", ""),
		OrganizationID:    get("AHOY_IAMKIT_ORGANIZATION_ID", ""),
		Application:       get("AHOY_IAMKIT_APPLICATION_ID", ""),
		ResourceID:        get("AHOY_IAMKIT_RESOURCE_ID", ""),
		ClientID:          get("AHOY_IAMKIT_CLIENT_ID", ""),
		Audience:          get("AHOY_IAMKIT_AUDIENCE", "ahoy-api"),

		ServiceAccountSecret:     get("AHOY_IAMKIT_SERVICE_ACCOUNT_SECRET", ""),
		ServiceAccountSecretFile: get("AHOY_IAMKIT_SERVICE_ACCOUNT_SECRET_FILE", ""),
	}
	c.IAM.Issuer = strings.TrimRight(get("AHOY_IAMKIT_ISSUER", c.IAM.PublicURL), "/")
	if problems != nil {
		return c, errx.Validation("invalid configuration: " + strings.Join(problems, "; "))
	}
	return c, nil
}

// ValidateServer checks what `serve` needs. Subcommands such as `migrate`
// validate only their own subset.
func (c Config) ValidateServer() error {
	var problems []string
	problems = append(problems, c.problemsDatabase()...)
	if len(c.SessionSecret) < secretbox.MinSecretLen {
		problems = append(problems, "AHOY_SESSION_SECRET must be at least 32 bytes (openssl rand -hex 32)")
	}
	if c.Env != "dev" && c.Env != "prod" {
		problems = append(problems, "AHOY_ENV must be dev or prod")
	}
	if _, err := url.ParseRequestURI(c.PublicURL); err != nil {
		problems = append(problems, "AHOY_PUBLIC_URL must be an absolute URL")
	}
	if c.IAM.Validation != "jwks" && c.IAM.Validation != "introspect" {
		problems = append(problems, "AHOY_IAMKIT_VALIDATION must be jwks or introspect")
	}
	if c.Env == "prod" && !c.CookieSecure() {
		problems = append(problems, "AHOY_PUBLIC_URL must be https in prod")
	}
	if c.IAM.AutoProvision && c.IAM.ManagementKey == "" && c.IAM.ManagementKeyFile == "" {
		problems = append(problems, "AHOY_IAMKIT_AUTO_PROVISION needs AHOY_IAMKIT_MANAGEMENT_KEY or AHOY_IAMKIT_MANAGEMENT_KEY_FILE")
	}
	if p := c.problemPages(); p != "" {
		problems = append(problems, p)
	}
	return joinProblems(problems)
}

// ValidateDatabase checks what `migrate` needs.
func (c Config) ValidateDatabase() error { return joinProblems(c.problemsDatabase()) }

// ValidateProvision checks what `bootstrap` needs. The session secret seals the
// service account's, so without it an account created earlier would be lost.
func (c Config) ValidateProvision() error {
	if c.IAM.ManagementKey == "" && c.IAM.ManagementKeyFile == "" {
		return errx.Validation("invalid configuration: AHOY_IAMKIT_MANAGEMENT_KEY or AHOY_IAMKIT_MANAGEMENT_KEY_FILE is required")
	}
	if !c.HasServiceAccount() && len(c.SessionSecret) < secretbox.MinSecretLen {
		return errx.Validation("invalid configuration: AHOY_SESSION_SECRET, the same one the server uses, or AHOY_IAMKIT_SERVICE_ACCOUNT_SECRET is required")
	}
	return nil
}

// HasServiceAccount reports whether the configuration brings the account the
// server acts with.
func (c Config) HasServiceAccount() bool {
	return c.IAM.ServiceAccountSecret != "" || c.IAM.ServiceAccountSecretFile != ""
}

func (c Config) problemsDatabase() []string {
	if c.DatabaseURL == "" {
		return []string{"AHOY_DATABASE_URL is required"}
	}
	return nil
}

// problemPages says what is wrong with the address of the pages. They are code
// of others, so they need a site of their own: a page may write the cookies of
// its whole site, and those of Ahoy must not be among them.
func (c Config) problemPages() string {
	if c.PagesURL == "" {
		return ""
	}
	u, err := url.Parse(c.PagesURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Path != "" || u.RawQuery != "" || u.User != nil ||
		!strings.HasPrefix(u.Host, "*.") || strings.Count(u.Host, "*") != 1 {
		return "AHOY_PAGES_URL must be like https://*.bots.example.com"
	}
	if c.Env != "prod" {
		return ""
	}
	if u.Scheme != "https" {
		return "AHOY_PAGES_URL must be https in prod"
	}
	own, err := url.Parse(c.PublicURL)
	if err == nil && siteOf(own.Hostname()) == siteOf(strings.TrimPrefix(u.Hostname(), "*.")) {
		return "AHOY_PAGES_URL must be in another domain than AHOY_PUBLIC_URL, not only in another subdomain"
	}
	return ""
}

// siteOf is the part of a name that shares cookies.
func siteOf(host string) string {
	if site, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
		return site
	}
	return host
}

func joinProblems(p []string) error {
	if len(p) == 0 {
		return nil
	}
	return errx.Validation("invalid configuration: " + strings.Join(p, "; "))
}

// CookieSecure reports whether cookies get the Secure attribute.
func (c Config) CookieSecure() bool { return strings.HasPrefix(c.PublicURL, "https://") }

// AllowedOrigins are the browser origins trusted for CORS and CSRF checks.
func (c Config) AllowedOrigins() []string {
	out := []string{c.PublicURL}
	for _, o := range c.CORSOrigin {
		if o != c.PublicURL {
			out = append(out, o)
		}
	}
	return out
}

// RedirectURI is the OAuth callback registered in iamkit.
func (c Config) RedirectURI() string { return c.PublicURL + "/auth/callback" }

// String redacts secrets, for logs.
func (c Config) String() string {
	return fmt.Sprintf("env=%s addr=%s public=%s iamkit=%s validation=%s provision=%t",
		c.Env, c.HTTPAddr, c.PublicURL, c.IAM.URL, c.IAM.Validation, c.IAM.AutoProvision)
}
