package workspacekey_test

import (
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey"
)

func TestSecretRoundTrip(t *testing.T) {
	tenant := identity.NewTenantID()
	secret, err := workspacekey.NewSecret(tenant)
	if err != nil {
		t.Fatal(err)
	}
	got, hash, err := workspacekey.ParseSecret(secret)
	if err != nil || got != tenant {
		t.Fatalf("want tenant %v, got %v (%v)", tenant, got, err)
	}
	if string(hash) != string(workspacekey.HashOf(secret)) {
		t.Fatal("hash differs")
	}
	if !strings.HasSuffix(secret, workspacekey.HintOf(secret)) || len(workspacekey.HintOf(secret)) != 4 {
		t.Fatal("hint is the last four characters")
	}
	other, _ := workspacekey.NewSecret(tenant)
	if other == secret {
		t.Fatal("secrets must differ")
	}
}

func TestParseSecretRejectsWhatIsNotOne(t *testing.T) {
	good, _ := workspacekey.NewSecret(identity.NewTenantID())
	for name, secret := range map[string]string{
		"empty":        "",
		"no prefix":    strings.TrimPrefix(good, "ahk_"),
		"bad tenant":   "ahk_nope_" + good[len(good)-43:],
		"short random": good[:len(good)-1],
		"long random":  good + "a",
		"no separator": "ahk_" + strings.ReplaceAll(good[4:], "_", "-"),
	} {
		if _, _, err := workspacekey.ParseSecret(secret); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestCreateValidate(t *testing.T) {
	if err := (workspacekey.Create{Name: "laptop"}).Validate(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", "  ", strings.Repeat("a", workspacekey.MaxNameLen+1)} {
		if err := (workspacekey.Create{Name: name}).Validate(); err == nil {
			t.Errorf("name %q should be invalid", name)
		}
	}
}
