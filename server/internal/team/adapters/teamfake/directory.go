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
	role     string
	issues   int
}

// Directory implements every port of the identity provider, for one team.
type Directory struct {
	mu           sync.Mutex
	members      []identity.UserID
	emails       map[string]bool            // of the members
	roles        map[identity.UserID]string // member unless told
	closed       []identity.OrganizationID
	organization identity.OrganizationID
	invitations  []invitation
	sends        bool                       // email
	accounts     map[string]identity.UserID // by confirmed address
	err          error
}

var (
	_ team.Directory   = (*Directory)(nil)
	_ team.Recruitment = (*Directory)(nil)
	_ team.Enrollment  = (*Directory)(nil)
	_ team.Invitations = (*Directory)(nil)
	_ team.Guests      = (*Directory)(nil)
)

// New returns a team with those members.
func New(members ...identity.UserID) *Directory {
	return &Directory{members: members, emails: map[string]bool{}, roles: map[identity.UserID]string{}, accounts: map[string]identity.UserID{}}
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

// AcceptAs makes user a member with the open invitation of an email.
func (d *Directory) AcceptAs(email string, user identity.UserID) {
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

// Standing implements team.Queries.
func (d *Directory) Standing(_ context.Context, _ identity.TenantID, user identity.UserID) (team.Standing, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.err != nil || !slices.Contains(d.members, user) {
		return team.Standing{}, d.err
	}
	for _, r := range permission.Roles() {
		if r.Name == d.role(user) {
			return team.Standing{Active: true, Permissions: r.Permissions}, nil
		}
	}
	return team.Standing{Active: true}, nil
}

// IsGuest implements team.Guests, which works while the provider does not.
func (d *Directory) IsGuest(_ context.Context, _ identity.TenantID, user identity.UserID) (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return !slices.Contains(d.members, user) || d.role(user) == permission.RoleGuest, nil
}

// Guests implements team.Guests.
func (d *Directory) Guests(context.Context, identity.TenantID) ([]identity.UserID, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []identity.UserID
	for _, u := range d.members {
		if d.role(u) == permission.RoleGuest {
			out = append(out, u)
		}
	}
	return out, nil
}

// Active implements team.Queries.
func (d *Directory) Active(context.Context, identity.TenantID) ([]identity.UserID, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.members), d.err
}

// Invite implements team.Invitations.
func (d *Directory) Invite(ctx context.Context, tenant identity.TenantID, email string, guest bool) (team.Invited, error) {
	if guest {
		return d.Recruit(ctx, tenant, email, permission.RoleGuest)
	}
	return d.Recruit(ctx, tenant, email, permission.RoleMember)
}

// Mail makes the provider send email.
func (d *Directory) Mail() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.sends = true
}

// Register gives an account a confirmed address.
func (d *Directory) Register(user identity.UserID, email string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.accounts[email] = user
}

// SendsEmail implements team.Recruitment.
func (d *Directory) SendsEmail(context.Context) (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.sends, d.err
}

// Email implements team.Recruitment.
func (d *Directory) Email(_ context.Context, user identity.UserID) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for email, u := range d.accounts {
		if u == user {
			return email, d.err
		}
	}
	return "", d.err
}

// Enlist implements team.Recruitment.
func (d *Directory) Enlist(_ context.Context, _ identity.TenantID, user identity.UserID) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.err == nil && !slices.Contains(d.members, user) {
		d.members = append(d.members, user)
	}
	return d.err
}

func (d *Directory) delivery() team.Delivery {
	if d.sends {
		return team.DeliverySent
	}
	return team.DeliverySkipped
}

func (d *Directory) token(i int) string {
	return "ik_inv_" + strconv.Itoa(i) + "_" + strconv.Itoa(d.invitations[i].issues)
}

// Reissue implements team.Recruitment.
func (d *Directory) Reissue(_ context.Context, _ identity.TenantID, id string) (team.Invited, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	i, ok := d.find(id)
	if d.err != nil {
		return team.Invited{}, d.err
	}
	if !ok || d.invitations[i].revoked || !d.invitations[i].accepted.IsZero() {
		return team.Invited{}, errx.Conflict("not open")
	}
	d.invitations[i].issues++
	return team.Invited{ID: id, Token: d.token(i), ExpiresAt: time.Now().Add(7 * 24 * time.Hour), Delivery: d.delivery()}, nil
}

func (d *Directory) holding(token string) (int, error) {
	if d.err != nil {
		return 0, d.err
	}
	for i, inv := range d.invitations {
		if d.token(i) == token && !inv.revoked && inv.accepted.IsZero() {
			return i, nil
		}
	}
	return 0, team.ErrInvalidInvitation()
}

// Organization is the one that Preview and Accept answer for.
func (d *Directory) Organization(org identity.OrganizationID) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.organization = org
}

// Preview implements team.Enrollment.
func (d *Directory) Preview(_ context.Context, token string) (team.Preview, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	i, err := d.holding(token)
	if err != nil {
		return team.Preview{}, err
	}
	_, known := d.accounts[d.invitations[i].email]
	return team.Preview{Organization: d.organization, Email: d.invitations[i].email, PasswordRequired: !known}, nil
}

// Accept implements team.Enrollment. An address without an account gets one.
func (d *Directory) Accept(_ context.Context, input team.Acceptance) (team.Accepted, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	i, err := d.holding(input.Token)
	if err != nil {
		return team.Accepted{}, err
	}
	inv := &d.invitations[i]
	user, known := d.accounts[inv.email]
	if !known {
		user = identity.NewUserID()
		d.accounts[inv.email] = user
	}
	inv.accepted, d.emails[inv.email], d.roles[user] = user, true, inv.role
	if !slices.Contains(d.members, user) {
		d.members = append(d.members, user)
	}
	return team.Accepted{User: user, Organization: d.organization}, nil
}

// Recruit implements team.Recruitment.
func (d *Directory) Recruit(_ context.Context, _ identity.TenantID, email, role string) (team.Invited, error) {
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
		return team.Invited{ID: strconv.Itoa(i), ExpiresAt: expires, Delivery: team.DeliveryPending, Role: d.invitations[i].role}, nil
	}
	d.invitations = append(d.invitations, invitation{email: email, role: role})
	at := len(d.invitations) - 1
	return team.Invited{ID: strconv.Itoa(at), Token: d.token(at), ExpiresAt: expires, Delivery: d.delivery(), Role: role}, nil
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

// RevokeFor implements team.Recruitment.
func (d *Directory) RevokeFor(_ context.Context, _ identity.TenantID, email string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if i := d.open(email); i >= 0 && d.err == nil {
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

func (d *Directory) role(user identity.UserID) string {
	if r := d.roles[user]; r != "" {
		return r
	}
	return permission.RoleMember
}

// Found implements team.Administration.
func (d *Directory) Found(_ context.Context, _ string, owner identity.UserID) (identity.OrganizationID, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.err != nil {
		return identity.OrganizationID{}, d.err
	}
	if !slices.Contains(d.members, owner) {
		d.members = append(d.members, owner)
	}
	return identity.NewOrganizationID(), nil
}

// Close implements team.Administration.
func (d *Directory) Close(_ context.Context, organization identity.OrganizationID) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.err == nil {
		d.closed = append(d.closed, organization)
	}
	return d.err
}

// Closed returns the organizations that were closed.
func (d *Directory) Closed() []identity.OrganizationID {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.closed)
}

// Rename implements team.Administration.
func (d *Directory) Rename(context.Context, identity.TenantID, string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.err
}

// Colleagues implements team.Administration.
func (d *Directory) Colleagues(context.Context, identity.TenantID) ([]team.Colleague, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := []team.Colleague{}
	for _, u := range d.members {
		c := team.Colleague{User: u, Role: d.role(u)}
		for email, of := range d.accounts {
			if of == u {
				c.Email = email
			}
		}
		out = append(out, c)
	}
	return out, d.err
}

// SetRole implements team.Administration.
func (d *Directory) SetRole(_ context.Context, _ identity.TenantID, user identity.UserID, role string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.err == nil {
		d.roles[user] = role
	}
	return d.err
}

// Expel implements team.Administration.
func (d *Directory) Expel(_ context.Context, _ identity.TenantID, user identity.UserID) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.err == nil {
		d.members = slices.DeleteFunc(slices.Clone(d.members), func(u identity.UserID) bool { return u == user })
		delete(d.roles, user)
	}
	return d.err
}

// Add brings someone into the team.
func (d *Directory) Add(user identity.UserID) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !slices.Contains(d.members, user) {
		d.members = append(d.members, user)
	}
}

// Give is SetRole for a test that prepares a team.
func (d *Directory) Give(user identity.UserID, role string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.roles[user] = role
}
