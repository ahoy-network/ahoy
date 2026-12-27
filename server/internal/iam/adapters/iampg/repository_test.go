package iampg_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/iam"
	"github.com/ahoy-network/ahoy/server/internal/iam/adapters/iampg"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
)

func TestSaveFindUpsert(t *testing.T) {
	ctx := context.Background()
	repo := iampg.New(dbtest.Pool(t), nil)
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

func TestSecretIsSealed(t *testing.T) {
	ctx, tenant, pool := context.Background(), identity.NewTenantID(), dbtest.Pool(t)
	boxA, _ := secretbox.New(strings.Repeat("a", 32))
	boxB, _ := secretbox.New(strings.Repeat("b", 32))
	in := iam.Result{EnvironmentID: "env", ServiceAccount: iam.ServiceAccount{ID: "sa", Secret: "ik_svc_plain"}}

	if err := iampg.New(pool, nil).Save(ctx, tenant, in); err == nil {
		t.Fatal("a secret without a key to seal it must not be stored")
	}
	if err := iampg.New(pool, boxA).Save(ctx, tenant, in); err != nil {
		t.Fatal(err)
	}
	var raw string
	if err := pool.QueryRow(ctx, `SELECT result::text FROM iam_provisioning WHERE tenant_id = $1`, tenant).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, "ik_svc_plain") {
		t.Fatalf("stored in the clear: %s", raw)
	}
	if got, err := iampg.New(pool, boxA).Find(ctx, tenant); err != nil || got.ServiceAccount != in.ServiceAccount {
		t.Fatalf("same key: %+v %v", got.ServiceAccount, err)
	}
	if got, err := iampg.New(pool, boxB).Find(ctx, tenant); err != nil || got.ServiceAccount != (iam.ServiceAccount{ID: "sa"}) {
		t.Fatalf("another key: %+v %v", got.ServiceAccount, err)
	}
}
