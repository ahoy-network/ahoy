package permission_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/permission"
)

func TestEveryPermissionIsPrefixed(t *testing.T) {
	seen := map[permission.Permission]bool{}
	for _, d := range permission.Catalog() {
		if !strings.HasPrefix(string(d.Name), permission.Prefix+":") {
			t.Errorf("%s lacks the %q prefix iamkit requires", d.Name, permission.Prefix)
		}
		if d.Label == "" || seen[d.Name] {
			t.Errorf("%s: empty label or duplicate", d.Name)
		}
		seen[d.Name] = true
	}
	for _, want := range []permission.Permission{permission.WorkspaceRead, permission.WorkspaceWrite, permission.RoomRead,
		permission.RoomWrite, permission.RoomAdmin, permission.MessageSend, permission.ContextWrite} {
		if !seen[want] {
			t.Errorf("%s missing from the catalog", want)
		}
	}
}

func TestRolesUseCatalogOnly(t *testing.T) {
	roles := permission.Roles()
	names := []string{}
	for _, r := range roles {
		names = append(names, r.Name)
		for _, p := range r.Permissions {
			if !permission.Valid(p) {
				t.Errorf("role %s grants unknown permission %s", r.Name, p)
			}
		}
	}
	if !slices.Equal(names, []string{"owner", "admin", "member", "observer", "guest"}) {
		t.Fatalf("roles: %v", names)
	}
}

func TestRoleCapabilities(t *testing.T) {
	has := func(role string, p permission.Permission) bool {
		for _, r := range permission.Roles() {
			if r.Name == role {
				return slices.Contains(r.Permissions, p)
			}
		}
		t.Fatalf("no role %s", role)
		return false
	}
	if !has("owner", permission.AdminAccess) || !has("admin", permission.AdminAccess) {
		t.Error("owner and admin open the Admin area")
	}
	if has("member", permission.AdminAccess) || has("observer", permission.AdminAccess) {
		t.Error("member/observer must not open Admin")
	}
	if has("observer", permission.WorkspaceWrite) || has("observer", permission.MessageSend) || !has("observer", permission.WorkspaceRead) {
		t.Error("observer is read-only")
	}
	if !has("member", permission.MessageSend) || has("member", permission.RoomAdmin) {
		t.Error("member sends messages but does not administer rooms")
	}
	if len(permission.All()) != len(permission.Catalog()) {
		t.Error("All must list the whole catalog")
	}
}

func TestFromStringsKeepsOnlyKnown(t *testing.T) {
	got := permission.FromStrings([]string{"ahoy:room:read", "other:thing", "ahoy:nope", "ahoy:workspace:read"})
	if !slices.Equal(got, []permission.Permission{permission.RoomRead, permission.WorkspaceRead}) {
		t.Fatalf("got %v", got)
	}
	if got := permission.FromStrings(nil); got == nil || len(got) != 0 {
		t.Fatal("nil input yields an empty, non-nil slice")
	}
	if s := permission.Strings([]permission.Permission{permission.RoomRead}); s[0] != "ahoy:room:read" {
		t.Fatal("Strings")
	}
}
