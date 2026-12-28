package teamiamkit_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/team"
)

const (
	assignments = "/role-assignments"
	members     = "/organizations/" + org + "/members"
	created     = "0e0e0e0e-0000-4000-8000-000000000002"
)

func TestColleagues(t *testing.T) {
	ctx, tenant := context.Background(), identity.NewTenantID()
	ann, bob, gone := identity.NewUserID(), identity.NewUserID(), identity.NewUserID()
	held := func(user identity.UserID, organization, role string) map[string]any {
		return map[string]any{"organization_id": organization, "user_id": user.String(), "role_id": role}
	}
	f := &fakeIamkit{
		members: []map[string]any{member(ann, true), member(bob, true), member(gone, false)},
		routes: map[string]answer{"GET " + assignments: {200, map[string]any{"items": []any{
			held(ann, org, "r-member"), held(ann, org, "r-owner"), held(bob, created, "r-admin"), held(bob, org, "someone-else's"),
		}}}},
	}
	got, err := directory(t, f, tenant, "ik_svc_x").Colleagues(ctx, tenant)
	if err != nil || !slices.Equal(got, []team.Colleague{{User: ann, Role: permission.RoleOwner}, {User: bob}}) {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestChangesSurviveBeingRepeated(t *testing.T) {
	ctx, tenant, ann := context.Background(), identity.NewTenantID(), identity.NewUserID()
	taken, missing := apiError(409, "CONFLICT", "already"), apiError(404, "NOT_FOUND", "gone")
	f := &fakeIamkit{routes: map[string]answer{
		"POST " + assignments: taken, "DELETE /" + org + "/" + ann.String(): missing, "DELETE " + members + "/" + ann.String(): missing,
	}}
	d := directory(t, f, tenant, "ik_svc_x")
	if err := d.SetRole(ctx, tenant, ann, permission.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.calls[0], `"r-admin"`) || strings.HasPrefix(f.calls[0], "DELETE") {
		t.Errorf("the new role must come first: %v", f.calls)
	}
	f.calls = nil
	if err := d.Expel(ctx, tenant, ann); err != nil {
		t.Fatal(err)
	}
	if last := f.calls[len(f.calls)-1]; len(f.calls) != 5 || !strings.Contains(last, "/members/") {
		t.Errorf("every role goes before the membership: %v", f.calls)
	}
	f.routes["DELETE "+members+"/"+ann.String()] = apiError(500, "INTERNAL", "boom")
	if err := d.Expel(ctx, tenant, ann); errorType(err) != errx.TypeExternal {
		t.Errorf("a failure: %v", err)
	}
}

func TestFoundLeavesNothingOpenWhenItFails(t *testing.T) {
	ctx, tenant, ann := context.Background(), identity.NewTenantID(), identity.NewUserID()
	f := &fakeIamkit{routes: map[string]answer{
		"POST /organizations":             {201, map[string]any{"id": created}},
		"POST /memberships":               {status: 204},
		"POST " + assignments:             {status: 204},
		"PATCH /organizations/" + created: {status: 204},
	}}
	d := directory(t, f, tenant, "ik_svc_x")
	if got, err := d.Found(ctx, "Labs", ann); err != nil || got.String() != created || len(f.calls) != 3 {
		t.Fatalf("%s %v %v", got, err, f.calls)
	}
	f.calls = nil
	f.routes["POST "+assignments] = apiError(500, "INTERNAL", "boom")
	if _, err := d.Found(ctx, "Labs", ann); err == nil {
		t.Fatal("it has no owner")
	}
	if last := f.calls[len(f.calls)-1]; !strings.HasPrefix(last, "PATCH") || !strings.Contains(last, `"active":false`) {
		t.Fatalf("left open: %v", f.calls)
	}
}
