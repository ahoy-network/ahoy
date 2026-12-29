package config_test

import (
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/config"
)

func lookup(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

func valid() map[string]string {
	return map[string]string{
		"AHOY_DATABASE_URL":   "postgres://x@localhost/ahoy",
		"AHOY_SESSION_SECRET": strings.Repeat("s", 32),
	}
}

func TestDefaults(t *testing.T) {
	c, err := config.FromLookup(lookup(valid()))
	if err != nil {
		t.Fatal(err)
	}
	if c.Env != "dev" || c.HTTPAddr != ":8080" || c.PublicURL != "http://localhost:5173" || !c.AutoMigrate ||
		c.SessionTTL != 90*24*time.Hour || c.TenantID != config.DefaultTenantID || c.IAM.Validation != "jwks" ||
		c.IAM.Audience != "ahoy-api" || c.IAM.Issuer != c.IAM.PublicURL {
		t.Fatalf("defaults: %+v", c)
	}
	if c.RedirectURI() != "http://localhost:5173/auth/callback" || c.CookieSecure() {
		t.Fatalf("derived: %s secure=%v", c.RedirectURI(), c.CookieSecure())
	}
	if err := c.ValidateServer(); err != nil {
		t.Fatalf("defaults + db + secret must validate: %v", err)
	}
}

func TestOverridesAndTrimming(t *testing.T) {
	m := valid()
	m["AHOY_PUBLIC_URL"] = "https://ahoy.example.com/"
	m["AHOY_IAMKIT_URL"] = "http://iamkit:8080/"
	m["AHOY_IAMKIT_PUBLIC_URL"] = "https://iam.example.com/"
	m["AHOY_CORS_ORIGINS"] = " https://a.test/ , ,https://ahoy.example.com"
	m["AHOY_ENV"] = "prod"
	m["AHOY_AUTO_MIGRATE"] = "false"
	m["AHOY_SESSION_TTL"] = "2h"
	c, err := config.FromLookup(lookup(m))
	if err != nil {
		t.Fatal(err)
	}
	if c.PublicURL != "https://ahoy.example.com" || c.IAM.URL != "http://iamkit:8080" || c.IAM.Issuer != "https://iam.example.com" ||
		c.AutoMigrate || c.SessionTTL != 2*time.Hour || !c.CookieSecure() {
		t.Fatalf("overrides: %+v", c)
	}
	origins := c.AllowedOrigins()
	if len(origins) != 2 || origins[0] != "https://ahoy.example.com" || origins[1] != "https://a.test" {
		t.Fatalf("origins (public first, deduplicated): %v", origins)
	}
}

func TestParseErrors(t *testing.T) {
	for k, v := range map[string]string{"AHOY_AUTO_MIGRATE": "maybe", "AHOY_SESSION_TTL": "forever", "AHOY_SHUTDOWN_TIMEOUT": "-1s"} {
		m := valid()
		m[k] = v
		if _, err := config.FromLookup(lookup(m)); err == nil || !strings.Contains(err.Error(), k) {
			t.Errorf("%s=%s: want error naming the variable, got %v", k, v, err)
		}
	}
}

func TestValidateServerReportsEveryProblem(t *testing.T) {
	c, _ := config.FromLookup(lookup(map[string]string{"AHOY_ENV": "staging", "AHOY_IAMKIT_VALIDATION": "magic"}))
	err := c.ValidateServer()
	if err == nil {
		t.Fatal("want error")
	}
	for _, want := range []string{"AHOY_DATABASE_URL", "AHOY_SESSION_SECRET", "AHOY_ENV", "AHOY_IAMKIT_VALIDATION"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %s in %q", want, err)
		}
	}
}

func TestProdRequiresHTTPS(t *testing.T) {
	m := valid()
	m["AHOY_ENV"] = "prod"
	c, _ := config.FromLookup(lookup(m))
	if err := c.ValidateServer(); err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("want https error, got %v", err)
	}
}

func TestAutoProvisionNeedsKey(t *testing.T) {
	m := valid()
	m["AHOY_IAMKIT_AUTO_PROVISION"] = "true"
	c, _ := config.FromLookup(lookup(m))
	if err := c.ValidateServer(); err == nil || !strings.Contains(err.Error(), "MANAGEMENT_KEY") {
		t.Fatalf("got %v", err)
	}
	m["AHOY_IAMKIT_MANAGEMENT_KEY"] = "ik_mgmt_x"
	c, _ = config.FromLookup(lookup(m))
	if err := c.ValidateServer(); err != nil {
		t.Fatal(err)
	}
}

func TestSubsetValidators(t *testing.T) {
	c, _ := config.FromLookup(lookup(nil))
	if err := c.ValidateDatabase(); err == nil {
		t.Fatal("database url required")
	}
	if err := c.ValidateProvision(); err == nil {
		t.Fatal("management key required")
	}
	m := map[string]string{"AHOY_DATABASE_URL": "postgres://x", "AHOY_IAMKIT_MANAGEMENT_KEY_FILE": "/run/key.json"}
	c, _ = config.FromLookup(lookup(m))
	if err := c.ValidateProvision(); err == nil || !strings.Contains(err.Error(), "AHOY_SESSION_SECRET") {
		t.Fatalf("a key to seal the service account with is required: %v", err)
	}
	for k, v := range map[string]string{
		"AHOY_SESSION_SECRET":                     strings.Repeat("s", 32),
		"AHOY_IAMKIT_SERVICE_ACCOUNT_SECRET":      "ik_svc_x",
		"AHOY_IAMKIT_SERVICE_ACCOUNT_SECRET_FILE": "/run/svc",
	} {
		with := maps.Clone(m)
		with[k] = v
		c, _ = config.FromLookup(lookup(with))
		if c.ValidateDatabase() != nil || c.ValidateProvision() != nil {
			t.Errorf("subsets should pass with %s", k)
		}
	}
}

func TestStringRedactsSecrets(t *testing.T) {
	m := valid()
	m["AHOY_IAMKIT_MANAGEMENT_KEY"] = "ik_mgmt_topsecret"
	c, _ := config.FromLookup(lookup(m))
	s := c.String()
	if strings.Contains(s, "topsecret") || strings.Contains(s, strings.Repeat("s", 32)) || strings.Contains(s, "postgres://") {
		t.Fatalf("secret leaked: %s", s)
	}
}

func TestThePagesOfBotsNeedASiteOfTheirOwn(t *testing.T) {
	for address, want := range map[string]bool{
		"":                              true,
		"https://*.ahoybots.net":        true,
		"https://*.bots.elsewhere.com":  true,
		"https://bots.elsewhere.com":    false,
		"https://a.*.elsewhere.com":     false,
		"https://*.elsewhere.com/pages": false,
		"http://*.elsewhere.com":        false,
		"https://*.bots.example.com":    false, // the cookies of Ahoy are there
		"https://*.example.com":         false,
	} {
		c := config.Config{Env: "prod", PublicURL: "https://ahoy.example.com", PagesURL: address}
		err := c.ValidateServer()
		if got := err == nil || !strings.Contains(err.Error(), "AHOY_PAGES_URL"); got != want {
			t.Errorf("%q: %v", address, err)
		}
	}
}
