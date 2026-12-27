package iam_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/iam"
	"github.com/ahoy-network/ahoy/server/internal/permission"
)

func spec(roles ...permission.Role) iam.Spec { return iam.Spec{Roles: roles} }

func TestCheckCatalog(t *testing.T) {
	owner := permission.Role{Name: "owner", Permissions: []permission.Permission{"ahoy:b", "ahoy:a"}}
	member := permission.Role{Name: "member", Permissions: []permission.Permission{"ahoy:a"}}
	stored := iam.Result{Grants: spec(owner, member).Grants()}

	reordered := permission.Role{Name: "owner", Permissions: []permission.Permission{"ahoy:a", "ahoy:b"}}
	if err := stored.CheckCatalog(spec(member, reordered)); err != nil {
		t.Errorf("order must not matter: %v", err)
	}

	grown := permission.Role{Name: "owner", Permissions: []permission.Permission{"ahoy:a", "ahoy:b", "ahoy:c"}}
	for name, s := range map[string]iam.Spec{
		"new permission":  spec(grown, member),
		"role changed":    spec(owner, permission.Role{Name: "member"}),
		"role added":      spec(owner, member, permission.Role{Name: "guest"}),
		"role removed":    spec(owner),
		"nothing at all":  spec(),
		"different names": spec(owner, permission.Role{Name: "guest", Permissions: member.Permissions}),
	} {
		if err := stored.CheckCatalog(s); err == nil {
			t.Errorf("%s: a stale catalog went unnoticed", name)
		}
	}
	if err := (iam.Result{}).CheckCatalog(spec(owner)); err == nil {
		t.Error("a result without a catalog must be stale")
	}
}
