package machine_test

import (
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/machine"
)

func TestSecretRoundTrip(t *testing.T) {
	tenant := identity.NewTenantID()
	secret, err := machine.NewSecret(tenant)
	if err != nil {
		t.Fatal(err)
	}
	got, hash, err := machine.ParseSecret(secret)
	if err != nil || got != tenant {
		t.Fatalf("want tenant %v, got %v (%v)", tenant, got, err)
	}
	if string(hash) != string(machine.HashOf(secret)) {
		t.Fatal("hash differs")
	}
	if !strings.HasSuffix(secret, machine.HintOf(secret)) || len(machine.HintOf(secret)) != 4 {
		t.Fatal("hint is the last four characters")
	}
	if other, _ := machine.NewSecret(tenant); other == secret {
		t.Fatal("secrets must differ")
	}
}

func TestParseSecretRejectsWhatIsNotOne(t *testing.T) {
	good, _ := machine.NewSecret(identity.NewTenantID())
	for name, secret := range map[string]string{
		"empty":           "",
		"a workspace key": "ahk_" + strings.TrimPrefix(good, "ahm_"),
		"bad tenant":      "ahm_nope_" + good[len(good)-43:],
		"short random":    good[:len(good)-1],
		"long random":     good + "a",
	} {
		if _, _, err := machine.ParseSecret(secret); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestSignInValidate(t *testing.T) {
	if err := (machine.SignIn{Name: strings.Repeat("ñ", machine.MaxNameLen)}).Validate(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", "  ", strings.Repeat("a", machine.MaxNameLen+1)} {
		if err := (machine.SignIn{Name: name}).Validate(); err == nil {
			t.Errorf("name %q should be invalid", name)
		}
	}
}
