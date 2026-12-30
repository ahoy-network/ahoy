package botpackpg_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/botpack/adapters/botpackpg"
	"github.com/ahoy-network/ahoy/server/internal/botpack/botpacktest"
	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
)

func box(t *testing.T, secret string) *secretbox.Box {
	t.Helper()
	b, err := secretbox.New(strings.Repeat(secret, secretbox.MinSecretLen))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestPostgresRepositoryContract(t *testing.T) {
	dbtest.URL(t) // skip cleanly when AHOY_TEST_DATABASE_URL is unset
	botpacktest.RunRepositoryContract(t, func(t *testing.T) botpack.Store {
		return botpackpg.New(dbtest.Pool(t), box(t, "a"))
	})
}

func TestSecretsAreSealed(t *testing.T) {
	pool, ctx := dbtest.Pool(t), t.Context()
	tenant, bot, ann := identity.NewTenantID(), identity.ProgramOf(identity.NewWorkspaceID()), identity.NewUserID()
	repo := botpackpg.New(pool, box(t, "a"))
	p := botpack.Package{ID: identity.NewBotPackageID(), Tenant: tenant, By: ann, Size: 1, CreatedAt: time.Now()}
	if err := repo.Create(ctx, p); err != nil {
		t.Fatal(err)
	}
	p.Manifest, p.Program = &botpack.Manifest{Name: "x"}, bot
	if err := repo.Update(ctx, p); err != nil {
		t.Fatal(err)
	}
	s := botpack.Setup{Tenant: tenant, Program: bot, Package: p.ID, Values: map[string]string{}, Secrets: map[string]botpack.Secret{"key": {Value: "in the clear", By: ann}}, UpdatedAt: time.Now()}
	if err := repo.SaveSetup(ctx, s); err != nil {
		t.Fatal(err)
	}
	var sealed []byte
	if err := pool.QueryRow(ctx, `SELECT sealed FROM bot_secrets`).Scan(&sealed); err != nil || bytes.Contains(sealed, []byte("clear")) {
		t.Fatalf("stored %q, %v", sealed, err)
	}
	got, err := botpackpg.New(pool, box(t, "b")).Setup(ctx, tenant, bot)
	if err != nil || len(got.Secrets) != 0 {
		t.Fatalf("with another key they are to be written again: %+v, %v", got.Secrets, err)
	}
}
