package roompg

import (
	"context"
	"errors"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/jackc/pgx/v5"
)

// Creation implements room.Repository.
func (r *Repository) Creation(ctx context.Context, tenant identity.TenantID) (room.Creation, error) {
	var c room.Creation
	err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT who, people FROM room_creation WHERE tenant_id = $1`, tenant).Scan(&c.Who, &c.People)
	if errors.Is(err, pgx.ErrNoRows) {
		return room.DefaultCreation(), nil
	}
	return c, errx.Wrap(err, "read who creates rooms", errx.TypeInternal)
}

// SaveCreation implements room.Repository.
func (r *Repository) SaveCreation(ctx context.Context, tenant identity.TenantID, c room.Creation) error {
	people := c.People
	if people == nil {
		people = []identity.UserID{}
	}
	_, err := database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO room_creation (tenant_id, who, people) VALUES ($1, $2, $3)
		ON CONFLICT (tenant_id) DO UPDATE SET who = $2, people = $3`, tenant, c.Who, people)
	return errx.Wrap(err, "save who creates rooms", errx.TypeInternal)
}
