// Package teamfake is an identity provider in memory, for tests.
package teamfake

import (
	"context"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/team"
)

// invitation is one to the team, open until it is accepted or revoked.
type invitation struct {
	email    string
	accepted identity.UserID
	revoked  bool
}

// Directory implements team.Queries and team.Invitations.
type Directory struct {
	mu          sync.Mutex
	members     []identity.UserID
	emails      map[string]bool // of the members
	invitations []invitation
	err         error
}

var (
	_ team.Queries     = (*Directory)(nil)
	_ team.Invitations = (*Directory)(nil)
)

// New returns a team with those members.
func New(members ...identity.UserID) *Directory {
	return &Directory{members: members, emails: map[string]bool{}}
}

// Fail makes every call return err; nil makes them work again.
func (d *Directory) Fail(err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.err = err
}

// Remove takes someone out of the team.
func (d *Directory) Remove(user identity.UserID) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.members = slices.DeleteFunc(slices.Clone(d.members), func(u identity.UserID) bool { return u == user })
}

// Accept makes user a member with the open invitation of an email.
func (d *Directory) Accept(email string, user identity.UserID) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if i := d.open(email); i >= 0 {
		d.invitations[i].accepted = user
		d.members, d.emails[email] = append(d.members, user), true
	}
}

// Pending reports whether an email has an open invitation.
func (d *Directory) Pending(email string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.open(email) >= 0
}

func (d *Directory) open(email string) int {
	return slices.IndexFunc(d.invitations, func(i invitation) bool {
		return i.email == email && i.accepted.IsZero() && !i.revoked
	})
}

// Standing implements team.Queries. Members hold the permissions of the role
// member.
func (d *Directory) Standing(_ context.Context, _ identity.TenantID, user identity.UserID) (team.Standing, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.err != nil || !slices.Contains(d.members, user) {
		return team.Standing{}, d.err
	}
	for _, r := range permission.Roles() {
		if r.Name == permission.RoleMember {
			return team.Standing{Active: true, Permissions: r.Permissions}, nil
		}
	}
	return team.Standing{Active: true}, nil
}

// Active implements team.Queries.
func (d *Directory) Active(context.Context, identity.TenantID) ([]identity.UserID, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.members), d.err
}

// Invite implements team.Invitations.
func (d *Directory) Invite(_ context.Context, _ identity.TenantID, email string) (team.Invited, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.err != nil {
		return team.Invited{}, d.err
	}
	if d.emails[email] {
		return team.Invited{}, errx.Conflict("already in the team")
	}
	expires := time.Now().Add(7 * 24 * time.Hour)
	if i := d.open(email); i >= 0 {
		return team.Invited{ID: strconv.Itoa(i), ExpiresAt: expires, Delivery: team.DeliveryPending}, nil
	}
	d.invitations = append(d.invitations, invitation{email: email})
	id := strconv.Itoa(len(d.invitations) - 1)
	return team.Invited{ID: id, Token: "ik_inv_" + id, ExpiresAt: expires, Delivery: team.DeliverySkipped}, nil
}

func (d *Directory) find(id string) (int, bool) {
	i, err := strconv.Atoi(id)
	return i, err == nil && i >= 0 && i < len(d.invitations)
}

// Revoke implements team.Invitations.
func (d *Directory) Revoke(_ context.Context, _ identity.TenantID, id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if i, ok := d.find(id); ok && d.err == nil && d.invitations[i].accepted.IsZero() {
		d.invitations[i].revoked = true
	}
	return d.err
}

// AcceptedBy implements team.Invitations.
func (d *Directory) AcceptedBy(_ context.Context, _ identity.TenantID, id string) (identity.UserID, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if i, ok := d.find(id); ok && d.err == nil {
		return d.invitations[i].accepted, nil
	}
	return identity.UserID{}, d.err
}
