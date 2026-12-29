package teamiamkit_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/team"
)

const (
	invite   = "POST /organizations/" + org + "/invitations"
	invites  = "GET /organizations/" + org + "/invitations"
	invite1  = "GET /organizations/" + org + "/invitations/i-1"
	revoke1  = "DELETE /organizations/" + org + "/invitations/i-1"
	previews = "POST /invitations/preview"
	accepts  = "POST /invitations/accept"
)

var expires = time.Date(2026, 5, 8, 9, 0, 0, 0, time.UTC)

func errorType(err error) errx.Type {
	var ex *errx.Error
	if errors.As(err, &ex) {
		return ex.Type
	}
	return ""
}

func invitation(email, status string) map[string]any {
	return map[string]any{"id": "i-1", "email": email, "status": status, "expires_at": expires}
}

func page(items ...map[string]any) answer {
	return answer{200, map[string]any{"items": items, "page": map[string]any{"total": len(items)}}}
}

func TestInvite(t *testing.T) {
	ctx, tenant := context.Background(), identity.NewTenantID()
	issued := invitation("new@acme.test", "pending")
	issued["token"], issued["delivery"] = "ik_inv_x", "skipped"
	conflict := apiError(409, "CONFLICT", "a pending invitation already exists for this email")

	for name, tc := range map[string]struct {
		routes map[string]answer
		want   team.Invited
		err    errx.Type
	}{
		"new": {map[string]answer{invite: {201, issued}},
			team.Invited{ID: "i-1", Token: "ik_inv_x", ExpiresAt: expires, Delivery: team.DeliverySkipped}, ""},
		"pending already": {map[string]answer{invite: conflict, invites: page(invitation("New@acme.test", "pending"))},
			team.Invited{ID: "i-1", ExpiresAt: expires, Delivery: team.DeliveryPending}, ""},
		"in the team": {map[string]answer{invite: conflict, invites: page(invitation("new@acme.test", "accepted"))},
			team.Invited{}, errx.TypeConflict},
		"refused email":       {map[string]answer{invite: apiError(400, "VALIDATION", "bad email")}, team.Invited{}, errx.TypeValidation},
		"inactive team":       {map[string]answer{invite: apiError(422, "BUSINESS", "organization is inactive")}, team.Invited{}, errx.TypeBusiness},
		"account not allowed": {map[string]answer{invite: apiError(403, "FORBIDDEN", "missing permission")}, team.Invited{}, errx.TypeExternal},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeIamkit{routes: tc.routes}
			got, err := directory(t, f, tenant, "ik_svc_x").Recruit(ctx, tenant, "new@acme.test", permission.RoleMember)
			if errorType(err) != tc.err || !got.ExpiresAt.Equal(tc.want.ExpiresAt) {
				t.Fatalf("%+v %v", got, err)
			}
			got.ExpiresAt = tc.want.ExpiresAt
			if got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
			if !strings.Contains(f.bodies[invite], `"r-member"`) {
				t.Errorf("invited with another role: %s", f.bodies[invite])
			}
		})
	}
}

func TestRevoke(t *testing.T) {
	ctx, tenant := context.Background(), identity.NewTenantID()
	for name, tc := range map[string]struct {
		answer answer
		err    errx.Type
	}{
		"pending":  {answer{204, nil}, ""},
		"unknown":  {apiError(404, "NOT_FOUND", "not found"), ""},
		"accepted": {apiError(422, "BUSINESS", "invitation is accepted"), ""},
		"down":     {apiError(500, "INTERNAL", "boom"), errx.TypeExternal},
	} {
		f := &fakeIamkit{routes: map[string]answer{revoke1: tc.answer}}
		if err := directory(t, f, tenant, "ik_svc_x").Revoke(ctx, tenant, "i-1"); errorType(err) != tc.err {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAcceptedBy(t *testing.T) {
	ctx, tenant, ann := context.Background(), identity.NewTenantID(), identity.NewUserID()
	accepted := invitation("new@acme.test", "accepted")
	accepted["accepted_user_id"] = ann.String()
	for name, tc := range map[string]struct {
		answer answer
		want   identity.UserID
		err    errx.Type
	}{
		"accepted": {answer{200, accepted}, ann, ""},
		"pending":  {answer{200, invitation("new@acme.test", "pending")}, identity.UserID{}, ""},
		"unknown":  {apiError(404, "NOT_FOUND", "not found"), identity.UserID{}, ""},
		"down":     {apiError(500, "INTERNAL", "boom"), identity.UserID{}, errx.TypeExternal},
	} {
		f := &fakeIamkit{routes: map[string]answer{invite1: tc.answer}}
		got, err := directory(t, f, tenant, "ik_svc_x").AcceptedBy(ctx, tenant, "i-1")
		if got != tc.want || errorType(err) != tc.err {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
}

func TestOnboarding(t *testing.T) {
	ctx, tenant := context.Background(), identity.NewTenantID()
	joiner := identity.NewUserID()
	preview := func(organization string) answer {
		return answer{200, map[string]any{
			"organization_id": organization, "organization_name": "Acme", "email": "n***@acme.test", "expires_at": expires, "password_required": true,
		}}
	}
	f := &fakeIamkit{routes: map[string]answer{previews: preview(org), accepts: {200, map[string]any{"user_id": joiner.String(), "organization_id": org}}}}
	d := directory(t, f, tenant, "")
	got, err := d.Preview(ctx, "tok")
	if err != nil || got.Team != "Acme" || got.Email != "n***@acme.test" || !got.PasswordRequired {
		t.Fatalf("preview: %+v %v", got, err)
	}
	in, err := d.Accept(ctx, team.Acceptance{Token: "tok", Name: " New ", Password: "secret"})
	if err != nil || in.User != joiner || in.Organization.String() != org {
		t.Fatalf("%+v %v", in, err)
	}
	if !strings.Contains(f.bodies[accepts], `"New"`) || f.tokens != 0 {
		t.Errorf("accepting needs no service account and trims the name: %s, %d tokens", f.bodies[accepts], f.tokens)
	}

	f.routes[previews] = preview(identity.NewOrganizationID().String())
	delete(f.bodies, accepts)
	if _, err := d.Accept(ctx, team.Acceptance{Token: "tok"}); errorType(err) != errx.TypeNotFound || f.bodies[accepts] != "" {
		t.Errorf("an invitation to another organization: %v, sent %q", err, f.bodies[accepts])
	}

	f.routes[previews] = preview(org)
	for name, tc := range map[string]struct {
		answer answer
		want   errx.Type
	}{
		"used":     {apiError(401, "AUTHORIZATION", "invalid invitation"), errx.TypeNotFound},
		"password": {apiError(400, "PASSWORD_POLICY", "password must be 12-72 characters long"), errx.TypeValidation},
		"full":     {apiError(422, "BUSINESS", "user limit reached"), errx.TypeBusiness},
		"throttle": {apiError(429, "RATE_LIMITED", "slow down"), errx.TypeBusiness},
		"down":     {apiError(500, "INTERNAL", "boom"), errx.TypeExternal},
	} {
		f.routes[accepts] = tc.answer
		if _, err := d.Accept(ctx, team.Acceptance{Token: "tok"}); errorType(err) != tc.want {
			t.Errorf("%s: %v, want %s", name, err, tc.want)
		}
	}
}

func TestEnlist(t *testing.T) {
	ctx, tenant, ann := context.Background(), identity.NewTenantID(), identity.NewUserID()
	account := "GET /users/" + ann.String()
	issued := invitation("ann@acme.test", "pending")
	issued["token"] = "ik_inv_x"
	removed := map[string]answer{
		"POST /memberships": apiError(409, "CONFLICT", "membership exists"), "POST " + assignments: {status: 204},
		account: {200, map[string]any{"id": ann.String(), "email": "ann@acme.test"}}, invite: {201, issued},
		previews: {200, map[string]any{"organization_id": org}}, accepts: {200, map[string]any{"user_id": ann.String(), "organization_id": org}},
	}
	for name, tc := range map[string]struct {
		f        *fakeIamkit
		accepted bool
	}{
		"new": {&fakeIamkit{routes: map[string]answer{"POST /memberships": {status: 204}, "POST " + assignments: {status: 204}}}, false},
		"in already": {&fakeIamkit{members: []map[string]any{member(ann, true)}, routes: map[string]answer{
			"POST /memberships": apiError(409, "CONFLICT", "membership exists"), "POST " + assignments: apiError(409, "CONFLICT", "has it")}}, false},
		"left before": {&fakeIamkit{members: []map[string]any{member(ann, false)}, routes: removed}, true},
	} {
		t.Run(name, func(t *testing.T) {
			if err := directory(t, tc.f, tenant, "ik_svc_x").Enlist(ctx, tenant, ann); err != nil {
				t.Fatal(err)
			}
			if (tc.f.bodies[accepts] != "") != tc.accepted {
				t.Errorf("accepted %q", tc.f.bodies[accepts])
			}
			if !strings.Contains(tc.f.bodies["POST "+assignments], `"r-member"`) {
				t.Errorf("roles: %s", tc.f.bodies["POST "+assignments])
			}
		})
	}
	f := &fakeIamkit{routes: map[string]answer{"POST /memberships": apiError(500, "INTERNAL", "boom")}}
	if err := directory(t, f, tenant, "ik_svc_x").Enlist(ctx, tenant, ann); errorType(err) != errx.TypeExternal {
		t.Errorf("down: %v", err)
	}
}

func TestReissue(t *testing.T) {
	ctx, tenant := context.Background(), identity.NewTenantID()
	issued := invitation("new@acme.test", "pending")
	issued["token"] = "ik_inv_y"
	for name, tc := range map[string]struct {
		answer answer
		token  string
		err    errx.Type
	}{
		"open":     {answer{200, issued}, "ik_inv_y", ""},
		"accepted": {apiError(422, "BUSINESS", "invitation is accepted"), "", errx.TypeConflict},
		"down":     {apiError(500, "INTERNAL", "boom"), "", errx.TypeExternal},
	} {
		f := &fakeIamkit{routes: map[string]answer{"POST /organizations/" + org + "/invitations/i-1/resend": tc.answer}}
		if got, err := directory(t, f, tenant, "ik_svc_x").Reissue(ctx, tenant, "i-1"); got.Token != tc.token || errorType(err) != tc.err {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
}

func TestEmailIsOnlyAConfirmedOne(t *testing.T) {
	ctx, ann := context.Background(), identity.NewUserID()
	for confirmed, want := range map[bool]string{true: "ann@acme.test", false: ""} {
		f := &fakeIamkit{routes: map[string]answer{"GET /users/" + ann.String(): {200, map[string]any{"id": ann.String(), "email": "ann@acme.test", "email_verified": confirmed}}}}
		if got, err := directory(t, f, identity.NewTenantID(), "ik_svc_x").Email(ctx, ann); err != nil || got != want {
			t.Errorf("confirmed %v: %q %v", confirmed, got, err)
		}
	}
}

func TestRevokeFor(t *testing.T) {
	ctx, tenant := context.Background(), identity.NewTenantID()
	for email, want := range map[string]bool{"New@acme.test": true, "other@acme.test": false} {
		f := &fakeIamkit{routes: map[string]answer{invites: page(invitation(email, "pending")), revoke1: {204, nil}}}
		if err := directory(t, f, tenant, "ik_svc_x").RevokeFor(ctx, tenant, "new@acme.test"); err != nil {
			t.Fatal(err)
		}
		if _, revoked := f.bodies[revoke1]; revoked != want {
			t.Errorf("%s revoked: %v", email, revoked)
		}
	}
}
