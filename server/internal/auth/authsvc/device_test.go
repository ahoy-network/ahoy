package authsvc_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/auth"
	"github.com/ahoy-network/ahoy/server/internal/auth/adapters/authfake"
	"github.com/ahoy-network/ahoy/server/internal/auth/authsvc"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/platform"
	"github.com/ahoy-network/ahoy/server/internal/txn"
)

func TestCompleteDeviceSaysWhoAndKeepsNoTokens(t *testing.T) {
	e := newEnv(t)
	d, err := e.svc.BeginDevice(ctx)
	if err != nil || d.Code == "" || d.UserCode == "" {
		t.Fatalf("begin: %+v %v", d, err)
	}
	e.idp.Approved[d.Code] = e.identity(time.Hour)
	p, err := e.svc.CompleteDevice(ctx, d.Code)
	if err != nil {
		t.Fatal(err)
	}
	if p.User != user || p.Tenant != tenant.ID || p.Email != "a@b.c" || p.Name != "Ann" {
		t.Fatalf("principal: %+v", p)
	}
	if e.repo.Len() != 0 {
		t.Fatal("a device sign-in opened a browser session")
	}
	for access := range e.idp.Tokens {
		if !slices.Contains(e.idp.Revoked, access) {
			t.Fatalf("%s is still valid", access)
		}
	}
	for refresh := range e.idp.Refreshes {
		if !slices.Contains(e.idp.Revoked, refresh) {
			t.Fatalf("%s is still valid", refresh)
		}
	}
	if got := e.rec.Types(); !slices.Equal(got, []string{auth.EventSignedIn}) {
		t.Fatalf("events: %v", got)
	}
}

func TestCompleteDeviceWithoutAResult(t *testing.T) {
	e := newEnv(t)
	if _, err := e.svc.CompleteDevice(ctx, ""); errType(err) != errx.TypeValidation {
		t.Fatalf("no code: %v", err)
	}
	e.idp.Refused["denied"], e.idp.Refused["old"] = auth.CodeDeviceDenied, auth.CodeDeviceExpired
	for device, want := range map[string]string{
		"waiting": auth.CodeDevicePending, "denied": auth.CodeDeviceDenied, "old": auth.CodeDeviceExpired,
	} {
		_, err := e.svc.CompleteDevice(ctx, device)
		var ex *errx.Error
		if !errors.As(err, &ex) || ex.Code != want || ex.Message == "" {
			t.Fatalf("%s: %v", device, err)
		}
	}
	if len(e.rec.Types()) != 0 {
		t.Fatal("something was published")
	}
}

var noTeamErr = errx.Forbidden("this organization has no team")

// noTeam is a resolver that knows no organization.
type noTeam struct{}

func (noTeam) Resolve(context.Context, identity.OrganizationID) (platform.Tenant, error) {
	return platform.Tenant{}, noTeamErr
}

func TestCompleteDeviceWithoutATeamIsRefusedAndRevoked(t *testing.T) {
	idp, rec := authfake.NewProvider(), &eventtest.Recorder{}
	svc := authsvc.New(idp, authfake.Verifier{P: idp}, authfake.NewRepository(), noTeam{}, txn.Inline{}, rec,
		authsvc.Options{SessionTTL: time.Hour}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	idp.Approved["theirs"] = authfake.Identity{User: user, Org: org}
	if _, err := svc.CompleteDevice(ctx, "theirs"); err == nil || err.Error() != noTeamErr.Error() {
		t.Fatalf("want %v, got %v", noTeamErr, err)
	}
	if len(idp.Revoked) == 0 || len(rec.Types()) != 0 {
		t.Fatalf("revoked %v, events %v", idp.Revoked, rec.Types())
	}
}
