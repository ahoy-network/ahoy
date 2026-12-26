package authpg_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/auth"
	"github.com/ahoy-network/ahoy/server/internal/auth/adapters/authpg"
	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
)

func session(hash string, expires time.Time) auth.Session {
	now := time.Now().UTC().Truncate(time.Microsecond)
	return auth.Session{
		ID: identity.NewSessionID(), Tenant: identity.NewTenantID(), User: identity.NewUserID(), Organization: identity.NewOrganizationID(),
		TokenHash: []byte(hash), Email: "a@b.c", Name: "Ann", AccessToken: "access-secret", RefreshToken: "refresh-secret",
		IDToken: "id-secret", AccessExpiresAt: now.Add(time.Hour), ExpiresAt: expires, CreatedAt: now,
	}
}

func TestSessionLifecycle(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.Pool(t)
	box, _ := secretbox.New(strings.Repeat("k", 32))
	repo := authpg.New(pool, box)

	s := session("hash-1", time.Now().Add(time.Hour).UTC().Truncate(time.Microsecond))
	if err := repo.Create(ctx, s); err != nil {
		t.Fatal(err)
	}

	// tokens are sealed at rest
	var raw []byte
	if err := pool.QueryRow(ctx, `SELECT access_token FROM auth_sessions WHERE id=$1`, s.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "access-secret") {
		t.Fatal("access token stored in clear text")
	}

	got, err := repo.FindByTokenHash(ctx, s.TokenHash)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != s.ID || got.AccessToken != "access-secret" || got.RefreshToken != "refresh-secret" || got.IDToken != "id-secret" ||
		got.User != s.User || got.Tenant != s.Tenant || got.Email != "a@b.c" || !got.ExpiresAt.Equal(s.ExpiresAt) {
		t.Fatalf("round trip: %+v", got)
	}

	s.AccessToken, s.RefreshToken, s.AccessExpiresAt = "new-access", "new-refresh", s.AccessExpiresAt.Add(time.Hour)
	if err := repo.UpdateTokens(ctx, s.ID, s); err != nil {
		t.Fatal(err)
	}
	got, _ = repo.FindByTokenHash(ctx, s.TokenHash)
	if got.AccessToken != "new-access" || got.RefreshToken != "new-refresh" || !got.AccessExpiresAt.Equal(s.AccessExpiresAt) {
		t.Fatalf("update: %+v", got)
	}
	if err := repo.UpdateTokens(ctx, identity.NewSessionID(), s); err == nil {
		t.Fatal("updating an unknown session must fail")
	}

	if err := repo.Delete(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.Delete(ctx, s.ID); err != nil {
		t.Fatalf("delete is idempotent: %v", err)
	}
	_, err = repo.FindByTokenHash(ctx, s.TokenHash)
	var ex *errx.Error
	if !errors.As(err, &ex) || ex.Type != errx.TypeNotFound {
		t.Fatalf("want NotFound, got %v", err)
	}
}

func TestSealedWithAnotherSecretCannotBeRead(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.Pool(t)
	boxA, _ := secretbox.New(strings.Repeat("a", 32))
	boxB, _ := secretbox.New(strings.Repeat("b", 32))
	s := session("hash-2", time.Now().Add(time.Hour).UTC())
	if err := authpg.New(pool, boxA).Create(ctx, s); err != nil {
		t.Fatal(err)
	}
	if _, err := authpg.New(pool, boxB).FindByTokenHash(ctx, s.TokenHash); err == nil {
		t.Fatal("rotated session secret must invalidate stored sessions")
	}
}

func TestDeleteExpired(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.Pool(t)
	box, _ := secretbox.New(strings.Repeat("k", 32))
	repo := authpg.New(pool, box)
	now := time.Now().UTC()
	live, dead := session("live", now.Add(time.Hour)), session("dead", now.Add(-time.Hour))
	for _, s := range []auth.Session{live, dead} {
		if err := repo.Create(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	n, err := repo.DeleteExpired(ctx, now)
	if err != nil || n != 1 {
		t.Fatalf("deleted %d: %v", n, err)
	}
	if _, err := repo.FindByTokenHash(ctx, live.TokenHash); err != nil {
		t.Fatalf("live session must remain: %v", err)
	}
}

func TestTokenHashIsUnique(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.Pool(t)
	box, _ := secretbox.New(strings.Repeat("k", 32))
	repo := authpg.New(pool, box)
	exp := time.Now().Add(time.Hour).UTC()
	if err := repo.Create(ctx, session("same", exp)); err != nil {
		t.Fatal(err)
	}
	if err := repo.Create(ctx, session("same", exp)); err == nil {
		t.Fatal("duplicate token hash must be rejected")
	}
}
