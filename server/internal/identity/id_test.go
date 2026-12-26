package identity_test

import (
	"encoding/json"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
)

func TestIDParsing(t *testing.T) {
	id := identity.NewWorkspaceID()
	back, err := identity.ParseWorkspaceID(id.String())
	if err != nil || back != id || id.IsZero() {
		t.Fatalf("round trip: %v", err)
	}
	for _, bad := range []string{"", "nope", "123"} {
		if _, err := identity.ParseUserID(bad); err == nil {
			t.Errorf("%q should not parse", bad)
		}
	}
	var zero identity.UserID
	if !zero.IsZero() {
		t.Fatal("zero value is invalid")
	}
}

func TestIDJSON(t *testing.T) {
	type doc struct {
		ID identity.UserID `json:"id"`
	}
	in := doc{ID: identity.NewUserID()}
	raw, _ := json.Marshal(in)
	var out doc
	if err := json.Unmarshal(raw, &out); err != nil || out != in {
		t.Fatalf("%s: %v", raw, err)
	}
	if err := json.Unmarshal([]byte(`{"id":"zzz"}`), &out); err == nil {
		t.Fatal("invalid uuid must fail")
	}
}

func TestPrincipalHas(t *testing.T) {
	p := identity.Principal{Permissions: []permission.Permission{permission.RoomRead}}
	if !p.Has(permission.RoomRead) || p.Has(permission.RoomWrite) {
		t.Fatal("Has")
	}
}
