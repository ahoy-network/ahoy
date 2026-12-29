package roompg

import (
	"context"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/jackc/pgx/v5"
)

const (
	findInvitation = `SELECT id, tenant_id, room_id, kind, role, token_hash, email, team_invitation, issued,
		max_uses, uses, invited_by, created_at, expires_at, revoked_at, guest
		FROM room_invitations WHERE tenant_id = $1 AND `
	unspent = `revoked_at IS NULL AND (max_uses = 0 OR uses < max_uses)`
)

func scanInvitation(row pgx.CollectableRow) (room.Invitation, error) {
	var i room.Invitation
	err := row.Scan(&i.ID, &i.Tenant, &i.Room, &i.Kind, &i.Role, &i.TokenHash, &i.Email, &i.TeamInvitation, &i.Issued,
		&i.MaxUses, &i.Uses, &i.InvitedBy, &i.CreatedAt, &i.ExpiresAt, &i.RevokedAt, &i.Guest)
	return i, err
}

// AddInvitation implements room.Repository.
func (r *Repository) AddInvitation(ctx context.Context, i room.Invitation) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO room_invitations
		(id, tenant_id, room_id, kind, role, token_hash, email, team_invitation, issued, max_uses, uses, invited_by, created_at, expires_at, revoked_at, guest)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
		i.ID, i.Tenant, i.Room, string(i.Kind), string(i.Role), i.TokenHash, i.Email, i.TeamInvitation, i.Issued,
		i.MaxUses, i.Uses, i.InvitedBy, i.CreatedAt, i.ExpiresAt, i.RevokedAt, i.Guest)
	return errx.Wrap(err, "insert invitation", errx.TypeInternal)
}

// FindInvitation implements room.Repository.
func (r *Repository) FindInvitation(ctx context.Context, tenant identity.TenantID, id identity.InvitationID) (room.Invitation, error) {
	return one(ctx, r, scanInvitation, "invitation", findInvitation+`id = $2`, tenant, id)
}

// FindInvitationByToken implements room.Repository.
func (r *Repository) FindInvitationByToken(ctx context.Context, tenant identity.TenantID, hash []byte) (room.Invitation, error) {
	return one(ctx, r, scanInvitation, "invitation", findInvitation+`token_hash = $2`, tenant, hash)
}

// UpdateInvitation implements room.Repository.
func (r *Repository) UpdateInvitation(ctx context.Context, i room.Invitation) error {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE room_invitations SET uses = $3, revoked_at = $4, token_hash = $5, expires_at = $6
		WHERE tenant_id = $1 AND id = $2`, i.Tenant, i.ID, i.Uses, i.RevokedAt, i.TokenHash, i.ExpiresAt)
	if err != nil {
		return errx.Wrap(err, "update invitation", errx.TypeInternal)
	}
	return found(tag, "invitation")
}

// OpenInvitations implements room.Repository.
func (r *Repository) OpenInvitations(ctx context.Context, tenant identity.TenantID, id identity.RoomID, at time.Time, page query.Pagination) (query.Paginated[room.Invitation], error) {
	const open = `room_id = $2 AND (kind = 'email' OR expires_at > $3) AND ` + unspent
	page = page.Normalize()
	out := query.Paginated[room.Invitation]{Page: query.Page{Limit: page.Limit, Offset: page.Offset}}
	if err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT count(*) FROM room_invitations WHERE tenant_id = $1 AND `+open,
		tenant, id, at).Scan(&out.Page.Total); err != nil {
		return out, errx.Wrap(err, "count invitations", errx.TypeInternal)
	}
	var err error
	out.Items, err = all(ctx, r, scanInvitation, "list invitations", findInvitation+open+` ORDER BY created_at DESC, id LIMIT $4 OFFSET $5`,
		tenant, id, at, page.Limit, page.Offset)
	return out, err
}

// EmailInvitations implements room.Repository.
func (r *Repository) EmailInvitations(ctx context.Context, tenant identity.TenantID, email string) ([]room.Invitation, error) {
	return all(ctx, r, scanInvitation, "find invitations", findInvitation+`kind = 'email' AND email = $2 AND `+unspent+` ORDER BY created_at, id`,
		tenant, email)
}

// SharingInvitation implements room.Repository.
func (r *Repository) SharingInvitation(ctx context.Context, tenant identity.TenantID, teamInvitation string) ([]room.Invitation, error) {
	return all(ctx, r, scanInvitation, "find invitations", findInvitation+`kind = 'email' AND team_invitation = $2 ORDER BY created_at, id`,
		tenant, teamInvitation)
}

// IssuedFor implements room.Repository.
func (r *Repository) IssuedFor(ctx context.Context, tenant identity.TenantID, id identity.RoomID) ([]string, error) {
	return all(ctx, r, pgx.RowTo[string], "find invitations", `SELECT DISTINCT team_invitation FROM room_invitations
		WHERE tenant_id = $1 AND room_id = $2 AND issued AND `+unspent+` ORDER BY team_invitation`, tenant, id)
}

// OwnersExcept implements room.Repository.
func (r *Repository) OwnersExcept(ctx context.Context, tenant identity.TenantID, users []identity.UserID) ([]room.Member, error) {
	return all(ctx, r, scanMember, "find owners", memberSelect+` AND m.role = 'owner' AND m.user_id <> ALL($2::uuid[])`+memberOrder,
		tenant, identity.Strings(users))
}
