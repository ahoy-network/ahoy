package teampg

import (
	"context"
	"errors"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/jackc/pgx/v5"
)

const invitationColumns = `i.id, i.tenant_id, i.kind, i.state, i.token_hash, i.email, i.provider_id, i.role, i.rooms::text[], i.note,
	i.max_uses, i.uses, i.invited_by, i.decided_by, i.created_at, i.expires_at`

func scanInvitation(row pgx.CollectableRow) (team.Invitation, error) {
	var i team.Invitation
	var rooms []string
	var expires *time.Time
	if err := row.Scan(&i.ID, &i.Tenant, &i.Kind, &i.State, &i.TokenHash, &i.Email, &i.ProviderID, &i.Role, &rooms, &i.Note,
		&i.MaxUses, &i.Uses, &i.InvitedBy, &i.DecidedBy, &i.CreatedAt, &expires); err != nil {
		return i, err
	}
	if expires != nil {
		i.ExpiresAt = *expires
	}
	i.Rooms = make([]identity.RoomID, len(rooms))
	for n, raw := range rooms {
		id, err := identity.ParseRoomID(raw)
		if err != nil {
			return i, err
		}
		i.Rooms[n] = id
	}
	return i, nil
}

func ends(i team.Invitation) *time.Time {
	if i.ExpiresAt.IsZero() {
		return nil
	}
	return &i.ExpiresAt
}

// Door implements team.Repository.
func (r *Repository) Door(ctx context.Context, tenant identity.TenantID) (team.Door, error) {
	var d team.Door
	err := database.Q(ctx, r.pool).QueryRow(ctx,
		`SELECT invite_policy, invites_paused FROM teams WHERE tenant_id = $1 AND deleted_at IS NULL`, tenant).Scan(&d.Policy, &d.Paused)
	if errors.Is(err, pgx.ErrNoRows) {
		return d, team.ErrNoTeam()
	}
	return d, errx.Wrap(err, "read how people get into the team", errx.TypeInternal)
}

// SetDoor implements team.Repository.
func (r *Repository) SetDoor(ctx context.Context, tenant identity.TenantID, d team.Door) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx,
		`UPDATE teams SET invite_policy = $2, invites_paused = $3 WHERE tenant_id = $1`, tenant, string(d.Policy), d.Paused)
	return errx.Wrap(err, "change how people get into the team", errx.TypeInternal)
}

// AddInvitation implements team.Repository.
func (r *Repository) AddInvitation(ctx context.Context, i team.Invitation) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO team_invitations
		(id, tenant_id, kind, state, token_hash, email, provider_id, role, rooms, note, max_uses, uses, invited_by, decided_by, created_at, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::text[]::uuid[],$10,$11,$12,$13,$14,$15,$16)`,
		i.ID, i.Tenant, string(i.Kind), string(i.State), i.TokenHash, i.Email, i.ProviderID, i.Role, identity.Strings(i.Rooms), i.Note,
		i.MaxUses, i.Uses, i.InvitedBy, i.DecidedBy, i.CreatedAt, ends(i))
	return errx.Wrap(err, "insert team invitation", errx.TypeInternal)
}

// UpdateInvitation implements team.Repository.
func (r *Repository) UpdateInvitation(ctx context.Context, i team.Invitation) error {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE team_invitations
		SET state = $3, uses = $4, expires_at = $5, decided_by = $6, provider_id = $7, token_hash = $8 WHERE tenant_id = $1 AND id = $2`,
		i.Tenant, i.ID, string(i.State), i.Uses, ends(i), i.DecidedBy, i.ProviderID, i.TokenHash)
	if err != nil {
		return errx.Wrap(err, "update team invitation", errx.TypeInternal)
	}
	if tag.RowsAffected() == 0 {
		return errNoInvitation()
	}
	return nil
}

func errNoInvitation() error { return errx.NotFound("invitation not found") }

func (r *Repository) invitations(ctx context.Context, where string, args ...any) ([]team.Invitation, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx,
		`SELECT `+invitationColumns+` FROM team_invitations i WHERE `+where+` ORDER BY i.created_at DESC, i.id`, args...)
	if err != nil {
		return nil, errx.Wrap(err, "read team invitations", errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, scanInvitation)
	return out, errx.Wrap(err, "read team invitations", errx.TypeInternal)
}

func (r *Repository) invitation(ctx context.Context, where string, args ...any) (team.Invitation, error) {
	found, err := r.invitations(ctx, where, args...)
	if err != nil {
		return team.Invitation{}, err
	}
	if len(found) == 0 {
		return team.Invitation{}, errNoInvitation()
	}
	return found[0], nil
}

// Invitation implements team.Repository.
func (r *Repository) Invitation(ctx context.Context, tenant identity.TenantID, id identity.InvitationID) (team.Invitation, error) {
	return r.invitation(ctx, `i.tenant_id = $1 AND i.id = $2`, tenant, id)
}

// Invitations implements team.Repository.
func (r *Repository) Invitations(ctx context.Context, tenant identity.TenantID) ([]team.Invitation, error) {
	return r.invitations(ctx, `i.tenant_id = $1 AND (i.state IN ('proposed', 'open') OR (i.state = 'declined' AND i.decided_by IS NOT NULL))`, tenant)
}

// FindInvitationByToken implements team.Finder.
func (r *Repository) FindInvitationByToken(ctx context.Context, hash []byte) (team.Invitation, error) {
	return r.invitation(ctx, `i.token_hash = $1`, hash)
}

// InvitationsFor implements team.Finder.
func (r *Repository) InvitationsFor(ctx context.Context, email string) ([]team.Invitation, error) {
	return r.invitations(ctx, `i.kind = 'email' AND i.email = $1 AND i.state = 'open'`, email)
}
