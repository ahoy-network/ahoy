package roommem

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// invited returns the matching invitations, oldest first.
func (r *Repository) invited(tenant identity.TenantID, match func(room.Invitation) bool) []room.Invitation {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []room.Invitation{}
	for _, i := range r.invitations {
		if i.Tenant == tenant && match(i) {
			out = append(out, i)
		}
	}
	slices.SortFunc(out, func(a, b room.Invitation) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID.String(), b.ID.String())
	})
	return out
}

func only(found []room.Invitation) (room.Invitation, error) {
	if len(found) == 0 {
		return room.Invitation{}, errx.NotFound("invitation not found")
	}
	return found[0], nil
}

// AddInvitation implements room.Repository.
func (r *Repository) AddInvitation(_ context.Context, i room.Invitation) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.invitations = append(r.invitations, i)
	return nil
}

// FindInvitation implements room.Repository.
func (r *Repository) FindInvitation(_ context.Context, tenant identity.TenantID, id identity.InvitationID) (room.Invitation, error) {
	return only(r.invited(tenant, func(i room.Invitation) bool { return i.ID == id }))
}

// FindInvitationByToken implements room.Repository.
func (r *Repository) FindInvitationByToken(_ context.Context, tenant identity.TenantID, hash []byte) (room.Invitation, error) {
	return only(r.invited(tenant, func(i room.Invitation) bool { return len(i.TokenHash) > 0 && bytes.Equal(i.TokenHash, hash) }))
}

// UpdateInvitation implements room.Repository.
func (r *Repository) UpdateInvitation(_ context.Context, x room.Invitation) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := slices.IndexFunc(r.invitations, func(o room.Invitation) bool { return o.Tenant == x.Tenant && o.ID == x.ID })
	if i < 0 {
		return errx.NotFound("invitation not found")
	}
	r.invitations[i].Uses, r.invitations[i].RevokedAt = x.Uses, x.RevokedAt
	r.invitations[i].TokenHash, r.invitations[i].ExpiresAt = x.TokenHash, x.ExpiresAt
	return nil
}

// OpenInvitations implements room.Repository.
func (r *Repository) OpenInvitations(_ context.Context, tenant identity.TenantID, id identity.RoomID, at time.Time, page query.Pagination) (query.Paginated[room.Invitation], error) {
	open := r.invited(tenant, func(i room.Invitation) bool { return i.Room == id && i.Redeemable(at) })
	slices.SortStableFunc(open, func(a, b room.Invitation) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return paged(open, page), nil
}

// EmailInvitations implements room.Repository.
func (r *Repository) EmailInvitations(_ context.Context, tenant identity.TenantID, email string) ([]room.Invitation, error) {
	return r.invited(tenant, func(i room.Invitation) bool {
		return i.Kind == room.InvitationEmail && i.Email == email && !i.Spent()
	}), nil
}

// SharingInvitation implements room.Repository.
func (r *Repository) SharingInvitation(_ context.Context, tenant identity.TenantID, teamInvitation string) ([]room.Invitation, error) {
	return r.invited(tenant, func(i room.Invitation) bool {
		return i.Kind == room.InvitationEmail && i.TeamInvitation == teamInvitation
	}), nil
}

// IssuedFor implements room.Repository.
func (r *Repository) IssuedFor(_ context.Context, tenant identity.TenantID, id identity.RoomID) ([]string, error) {
	out := []string{}
	for _, i := range r.invited(tenant, func(i room.Invitation) bool { return i.Room == id && i.Issued && !i.Spent() }) {
		out = append(out, i.TeamInvitation)
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// OwnersExcept implements room.Repository.
func (r *Repository) OwnersExcept(_ context.Context, tenant identity.TenantID, users []identity.UserID) ([]room.Member, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.search(tenant, func(m room.Member) bool { return m.Role == room.RoleOwner && !slices.Contains(users, m.User) }), nil
}
