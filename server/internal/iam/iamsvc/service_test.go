package iamsvc_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/iam"
	"github.com/ahoy-network/ahoy/server/internal/iam/iamsvc"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

type fakeProvisioner struct {
	next    iam.Result
	stored  iam.Result
	revoked []string
}

func (f *fakeProvisioner) Ensure(_ context.Context, _ iam.Spec, stored iam.Result) (iam.Result, error) {
	f.stored = stored
	return f.next, nil
}

func (f *fakeProvisioner) RevokeServiceAccount(_ context.Context, _, id string) error {
	f.revoked = append(f.revoked, id)
	return nil
}

type fakeRepo struct {
	result  *iam.Result
	saveErr error
}

func (f *fakeRepo) Save(_ context.Context, _ identity.TenantID, r iam.Result) error {
	if f.saveErr == nil {
		f.result = &r
	}
	return f.saveErr
}

func (f *fakeRepo) Find(context.Context, identity.TenantID) (iam.Result, error) {
	if f.result == nil {
		return iam.Result{}, errx.NotFound("nothing")
	}
	return *f.result, nil
}

func TestReplacedAccountIsRevokedOnceTheNewOneIsStored(t *testing.T) {
	ctx, tenant := context.Background(), identity.NewTenantID()
	result := func(env, account string) iam.Result {
		return iam.Result{EnvironmentID: env, ServiceAccount: iam.ServiceAccount{ID: account, Secret: "s"}}
	}
	prov, repo := &fakeProvisioner{}, &fakeRepo{}
	svc := iamsvc.New(prov, repo, slog.New(slog.NewTextHandler(io.Discard, nil)))
	run := func(next iam.Result) error {
		prov.next = next
		_, err := svc.Provision(ctx, tenant, iam.Spec{RedirectURIs: []string{"https://x/cb"}})
		return err
	}

	for range 2 {
		if err := run(result("env", "a")); err != nil {
			t.Fatal(err)
		}
	}
	if prov.stored.ServiceAccount.ID != "a" || len(prov.revoked) != 0 {
		t.Fatalf("same account: stored %+v, revoked %v", prov.stored, prov.revoked)
	}

	repo.saveErr = errors.New("database down")
	if err := run(result("env", "b")); err == nil || len(prov.revoked) != 0 {
		t.Fatalf("nothing saved, nothing revoked: %v %v", err, prov.revoked)
	}
	repo.saveErr = nil
	if err := run(result("env", "b")); err != nil || len(prov.revoked) != 1 || prov.revoked[0] != "a" {
		t.Fatalf("replaced: %v %v", err, prov.revoked)
	}
	if err := run(result("other", "c")); err != nil || len(prov.revoked) != 1 {
		t.Fatalf("an account of another environment is not ours to revoke here: %v %v", err, prov.revoked)
	}
}
