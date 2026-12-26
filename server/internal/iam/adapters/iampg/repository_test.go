package iampg_test

import (
	"context"
	"errors"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/iam"
	"github.com/ahoy-network/ahoy/server/internal/iam/adapters/iampg"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

func TestSaveFindUpsert(t *testing.T) {
	ctx := context.Background()
	repo := iampg.New(dbtest.Pool(t))
	tenant := identity.NewTenantID()

	_, err := repo.Find(ctx, tenant)
	var ex *errx.Error
	if !errors.As(err, &ex) || ex.Type != errx.TypeNotFound {
		t.Fatalf("want NotFound before provisioning, got %v", err)
	}
	first := iam.Result{EnvironmentID: "env-1", ClientID: "client-1", Roles: map[string]string{"owner": "r1"}}
	if err := repo.Save(ctx, tenant, first); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Find(ctx, tenant)
	if err != nil || got.EnvironmentID != "env-1" || got.Roles["owner"] != "r1" {
		t.Fatalf("find: %+v %v", got, err)
	}
	if err := repo.Save(ctx, tenant, iam.Result{EnvironmentID: "env-2"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := repo.Find(ctx, tenant); got.EnvironmentID != "env-2" {
		t.Fatalf("second save should overwrite: %+v", got)
	}
	if _, err := repo.Find(ctx, identity.NewTenantID()); err == nil {
		t.Fatal("another tenant has nothing stored")
	}
}
