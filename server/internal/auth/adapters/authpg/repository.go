// Package authpg stores browser sessions in Postgres. Provider tokens are
// sealed with AES-GCM (secretbox) before they reach the table.
package authpg

import (
	"context"
	"errors"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/auth"
	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository implements auth.Repository.
type Repository struct {
	pool *pgxpool.Pool
	box  *secretbox.Box
}

var _ auth.Repository = (*Repository)(nil)

// New returns a Repository.
func New(pool *pgxpool.Pool, box *secretbox.Box) *Repository {
	return &Repository{pool: pool, box: box}
}

const columns = `id, tenant_id, user_id, organization_id, token_hash, email, name,
	access_token, refresh_token, id_token, access_expires_at, expires_at, created_at`

func (r *Repository) seal(s string) ([]byte, error) {
	b, err := r.box.Seal([]byte(s))
	return b, errx.Wrap(err, "seal token", errx.TypeInternal)
}

func (r *Repository) open(b []byte) (string, error) {
	p, err := r.box.Open(b)
	if err != nil {
		return "", errx.Wrap(err, "open token", errx.TypeInternal)
	}
	return string(p), nil
}

// Create inserts a session.
func (r *Repository) Create(ctx context.Context, s auth.Session) error {
	access, err := r.seal(s.AccessToken)
	if err != nil {
		return err
	}
	refresh, err := r.seal(s.RefreshToken)
	if err != nil {
		return err
	}
	idt, err := r.seal(s.IDToken)
	if err != nil {
		return err
	}
	_, err = database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO auth_sessions (`+columns+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		s.ID, s.Tenant, s.User, s.Organization, s.TokenHash, s.Email, s.Name, access, refresh, idt,
		s.AccessExpiresAt, s.ExpiresAt, s.CreatedAt)
	return errx.Wrap(err, "insert session", errx.TypeInternal)
}

// FindByTokenHash returns the session or NotFound.
func (r *Repository) FindByTokenHash(ctx context.Context, hash []byte) (auth.Session, error) {
	var s auth.Session
	var access, refresh, idt []byte
	err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT `+columns+` FROM auth_sessions WHERE token_hash = $1`, hash).Scan(
		&s.ID, &s.Tenant, &s.User, &s.Organization, &s.TokenHash, &s.Email, &s.Name,
		&access, &refresh, &idt, &s.AccessExpiresAt, &s.ExpiresAt, &s.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.Session{}, errx.NotFound("session not found")
	}
	if err != nil {
		return auth.Session{}, errx.Wrap(err, "find session", errx.TypeInternal)
	}
	if s.AccessToken, err = r.open(access); err != nil {
		return auth.Session{}, err
	}
	if s.RefreshToken, err = r.open(refresh); err != nil {
		return auth.Session{}, err
	}
	if s.IDToken, err = r.open(idt); err != nil {
		return auth.Session{}, err
	}
	return s, nil
}

// UpdateTokens replaces the provider tokens of a session.
func (r *Repository) UpdateTokens(ctx context.Context, id identity.SessionID, t auth.Session) error {
	access, err := r.seal(t.AccessToken)
	if err != nil {
		return err
	}
	refresh, err := r.seal(t.RefreshToken)
	if err != nil {
		return err
	}
	idt, err := r.seal(t.IDToken)
	if err != nil {
		return err
	}
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE auth_sessions SET access_token=$2, refresh_token=$3, id_token=$4, access_expires_at=$5 WHERE id=$1`,
		id, access, refresh, idt, t.AccessExpiresAt)
	if err != nil {
		return errx.Wrap(err, "update session", errx.TypeInternal)
	}
	if tag.RowsAffected() == 0 {
		return errx.NotFound("session not found")
	}
	return nil
}

// Delete removes a session (idempotent).
func (r *Repository) Delete(ctx context.Context, id identity.SessionID) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `DELETE FROM auth_sessions WHERE id = $1`, id)
	return errx.Wrap(err, "delete session", errx.TypeInternal)
}

// DeleteExpired removes sessions past their lifetime.
func (r *Repository) DeleteExpired(ctx context.Context, now time.Time) (int, error) {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `DELETE FROM auth_sessions WHERE expires_at <= $1`, now)
	if err != nil {
		return 0, errx.Wrap(err, "delete expired sessions", errx.TypeInternal)
	}
	return int(tag.RowsAffected()), nil
}
