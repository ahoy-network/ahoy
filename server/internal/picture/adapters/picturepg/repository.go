// Package picturepg is the Postgres adapter of picture.Repository.
package picturepg

import (
	"context"
	"errors"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/picture"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository stores pictures in the pictures table.
type Repository struct{ pool *pgxpool.Pool }

var _ picture.Repository = (*Repository)(nil)

// New returns a Repository over pool.
func New(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

// Save implements picture.Repository.
func (r *Repository) Save(ctx context.Context, p picture.Picture) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO pictures (tenant_id, kind, subject_id, version, content_type, data, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (tenant_id, kind, subject_id) DO UPDATE
		SET version = EXCLUDED.version, content_type = EXCLUDED.content_type, data = EXCLUDED.data, updated_at = EXCLUDED.updated_at`,
		p.Tenant, string(p.Subject.Kind), p.Subject.ID(p.Tenant), p.Version, p.ContentType, p.Data, p.UpdatedAt)
	return errx.Wrap(err, "save picture", errx.TypeInternal)
}

// Delete implements picture.Repository.
func (r *Repository) Delete(ctx context.Context, tenant identity.TenantID, subject picture.Subject) (bool, error) {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `DELETE FROM pictures WHERE tenant_id = $1 AND kind = $2 AND subject_id = $3`,
		tenant, string(subject.Kind), subject.ID(tenant))
	if err != nil {
		return false, errx.Wrap(err, "delete picture", errx.TypeInternal)
	}
	return tag.RowsAffected() == 1, nil
}

// Find implements picture.Repository.
func (r *Repository) Find(ctx context.Context, tenant identity.TenantID, subject picture.Subject) (picture.Picture, error) {
	p := picture.Picture{Tenant: tenant, Info: picture.Info{Subject: subject}}
	err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT version, content_type, data, updated_at FROM pictures
		WHERE tenant_id = $1 AND kind = $2 AND subject_id = $3`, tenant, string(subject.Kind), subject.ID(tenant)).
		Scan(&p.Version, &p.ContentType, &p.Data, &p.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return picture.Picture{}, picture.NotFound()
	}
	if err != nil {
		return picture.Picture{}, errx.Wrap(err, "find picture", errx.TypeInternal)
	}
	if p.ContentType == picture.MascotType {
		p.Mascot = picture.ParseMascot(string(p.Data))
	}
	return p, nil
}

// List implements picture.Repository.
func (r *Repository) List(ctx context.Context, tenant identity.TenantID) ([]picture.Info, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT kind, subject_id::text, version,
		CASE WHEN content_type = $2 THEN convert_from(data, 'UTF8') ELSE '' END
		FROM pictures WHERE tenant_id = $1 ORDER BY kind, subject_id`, tenant, picture.MascotType)
	if err != nil {
		return nil, errx.Wrap(err, "list pictures", errx.TypeInternal)
	}
	defer rows.Close()
	out := []picture.Info{}
	for rows.Next() {
		var kind, id, version, mascot string
		if err := rows.Scan(&kind, &id, &version, &mascot); err != nil {
			return nil, errx.Wrap(err, "scan picture", errx.TypeInternal)
		}
		subject, err := picture.ParseSubject(tenant, picture.Kind(kind), id)
		if err != nil {
			return nil, errx.Wrap(err, "read the subject of a picture", errx.TypeInternal)
		}
		out = append(out, picture.Info{Subject: subject, Version: version, Mascot: picture.ParseMascot(mascot)})
	}
	return out, errx.Wrap(rows.Err(), "list pictures", errx.TypeInternal)
}
