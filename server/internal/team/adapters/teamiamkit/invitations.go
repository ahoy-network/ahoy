package teamiamkit

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/Abraxas-365/iamkit/sdk/apiclient"
	"github.com/Abraxas-365/iamkit/sdk/apierror"
	"github.com/Abraxas-365/iamkit/sdk/authclient"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/team"
)

var (
	_ team.Recruitment = (*Directory)(nil)
	_ team.Enrollment  = (*Directory)(nil)
)

// noDelivery is the source of an environment that sends no email.
const noDelivery = "none"

func (d *Directory) invited(i apiclient.IssuedInvitation) team.Invited {
	return team.Invited{ID: i.ID, Token: i.Token, ExpiresAt: i.ExpiresAt, Delivery: team.Delivery(i.Delivery), Role: d.roleIn(i.RoleIDs)}
}

// roleIn is what an invitation makes of someone.
func (d *Directory) roleIn(ids []string) string {
	for _, r := range permission.Roles() {
		if id := d.opts.Roles[r.Name]; id != "" && slices.Contains(ids, id) {
			return r.Name
		}
	}
	return ""
}

// Recruit implements team.Recruitment.
func (d *Directory) Recruit(ctx context.Context, tenant identity.TenantID, email, as string) (team.Invited, error) {
	role := d.opts.Roles[as]
	if role == "" {
		return team.Invited{}, errNoRoles()
	}
	var out team.Invited
	err := d.call(ctx, tenant, "invite people", func(env apiclient.Environment, org string) error {
		issued, err := env.Invite(ctx, org, apiclient.InvitationInput{Email: email, RoleIDs: d.withApps(role)})
		if status(err) == http.StatusConflict {
			return d.pending(ctx, env, org, email, &out)
		}
		var ae *apierror.Error
		if errors.As(err, &ae) && ae.HTTPStatus == http.StatusBadRequest {
			return errx.Validation(ae.Message).WithDetail("field", "email")
		}
		if errors.As(err, &ae) && ae.HTTPStatus == http.StatusUnprocessableEntity {
			return errx.Business(ae.Message)
		}
		if err != nil {
			return err
		}
		out = d.invited(issued)
		return nil
	})
	return out, err
}

// Reissue implements team.Recruitment.
func (d *Directory) Reissue(ctx context.Context, tenant identity.TenantID, id string) (team.Invited, error) {
	var out team.Invited
	err := d.call(ctx, tenant, "send invitations again", func(env apiclient.Environment, org string) error {
		issued, err := env.ResendInvitation(ctx, org, id)
		switch status(err) {
		case http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity:
			return errx.Conflict("this invitation is not open any more: make another")
		}
		out = d.invited(issued)
		return err
	})
	return out, err
}

// Enlist implements team.Recruitment. iamkit gives someone it removed back only
// to an invitation, so that is what they get, accepted at once.
func (d *Directory) Enlist(ctx context.Context, tenant identity.TenantID, user identity.UserID) error {
	role := d.opts.Roles[permission.RoleMember]
	if role == "" {
		return errNoRoles()
	}
	back := false
	err := d.call(ctx, tenant, "add members", func(env apiclient.Environment, org string) error {
		err := env.AddMember(ctx, apiclient.Membership{OrganizationID: org, UserID: user.String()})
		if back = status(err) == http.StatusConflict; back {
			return nil
		}
		return err
	})
	if err != nil {
		return err
	}
	if back {
		if err := d.bringBack(ctx, tenant, user); err != nil {
			return err
		}
	}
	return d.call(ctx, tenant, "give roles", func(env apiclient.Environment, org string) error {
		return d.assign(ctx, env, org, user, role)
	})
}

func (d *Directory) bringBack(ctx context.Context, tenant identity.TenantID, user identity.UserID) error {
	active, err := d.Active(ctx, tenant)
	if err != nil || slices.Contains(active, user) {
		return err
	}
	account, err := d.account(ctx, user)
	if err != nil {
		return err
	}
	if account.Email == "" {
		return errx.Business("this account has no email, so it cannot come back to the server")
	}
	inv, err := d.Recruit(ctx, tenant, account.Email, permission.RoleMember)
	if err == nil && inv.Token == "" {
		inv, err = d.Reissue(ctx, tenant, inv.ID)
	}
	if err != nil {
		return err
	}
	_, err = d.Accept(ctx, team.Acceptance{Token: inv.Token})
	return err
}

func (d *Directory) account(ctx context.Context, user identity.UserID) (apiclient.User, error) {
	var out apiclient.User
	err := d.ask(ctx, "read users", func(env apiclient.Environment) (err error) {
		out, err = env.User(ctx, user.String())
		return err
	})
	return out, err
}

// Email implements team.Recruitment.
func (d *Directory) Email(ctx context.Context, user identity.UserID) (string, error) {
	u, err := d.account(ctx, user)
	if err != nil || !u.EmailVerified {
		return "", err
	}
	return u.Email, nil
}

// SendsEmail implements team.Recruitment.
func (d *Directory) SendsEmail(ctx context.Context) (bool, error) {
	sends := false
	err := d.ask(ctx, "read email delivery", func(env apiclient.Environment) error {
		s, err := env.DeliveryStatus(ctx)
		sends = s.Source != noDelivery
		return err
	})
	return sends, err
}

// pending finds the open invitation of an email iamkit refuses to invite. When
// there is none, the person is in the team.
func (d *Directory) pending(ctx context.Context, env apiclient.Environment, org, email string, out *team.Invited) error {
	open, err := env.Invitations(ctx, org, "pending")
	if err != nil {
		return err
	}
	for _, inv := range open {
		if strings.EqualFold(inv.Email, email) {
			*out = team.Invited{ID: inv.ID, ExpiresAt: inv.ExpiresAt, Delivery: team.DeliveryPending, Role: d.roleIn(inv.RoleIDs)}
			return nil
		}
	}
	return errx.Conflict("this person is already in the server, so you can add them to channels").WithDetail("field", "email")
}

// Revoke implements team.Recruitment.
func (d *Directory) Revoke(ctx context.Context, tenant identity.TenantID, id string) error {
	return d.call(ctx, tenant, "revoke invitations", func(env apiclient.Environment, org string) error {
		err := env.RevokeInvitation(ctx, org, id)
		if s := status(err); s == http.StatusNotFound || s == http.StatusUnprocessableEntity {
			return nil // unknown, or accepted
		}
		return err
	})
}

// RevokeFor implements team.Recruitment.
func (d *Directory) RevokeFor(ctx context.Context, tenant identity.TenantID, email string) error {
	var open []apiclient.Invitation
	err := d.call(ctx, tenant, "read invitations", func(env apiclient.Environment, org string) (err error) {
		open, err = env.Invitations(ctx, org, "pending")
		return err
	})
	if err != nil {
		return err
	}
	for _, inv := range open {
		if !strings.EqualFold(inv.Email, email) {
			continue
		}
		if err := d.Revoke(ctx, tenant, inv.ID); err != nil {
			return err
		}
	}
	return nil
}

// AcceptedBy implements team.Recruitment.
func (d *Directory) AcceptedBy(ctx context.Context, tenant identity.TenantID, id string) (identity.UserID, error) {
	var inv apiclient.Invitation
	err := d.call(ctx, tenant, "read invitations", func(env apiclient.Environment, org string) (err error) {
		inv, err = env.Invitation(ctx, org, id)
		if status(err) == http.StatusNotFound {
			return nil
		}
		return err
	})
	if err != nil || inv.AcceptedUserID == "" {
		return identity.UserID{}, err
	}
	user, err := identity.ParseUserID(inv.AcceptedUserID)
	return user, errx.Wrap(err, "iamkit: invitation accepted by someone without a valid id", errx.TypeExternal)
}

// Preview implements team.Enrollment. A token of an organization
// that is no team of Ahoy is not valid here.
func (d *Directory) Preview(ctx context.Context, token string) (team.Preview, error) {
	p, err := d.auth.PreviewInvitation(ctx, token)
	if err != nil {
		return team.Preview{}, onboardingError(err, "preview an invitation")
	}
	org, err := identity.ParseOrganizationID(p.OrganizationID)
	if err != nil {
		return team.Preview{}, team.ErrInvalidInvitation()
	}
	if _, err := d.opts.Teams.FindByOrganization(ctx, org); err != nil {
		if errorIs(err, errx.TypeNotFound) {
			return team.Preview{}, team.ErrInvalidInvitation()
		}
		return team.Preview{}, err
	}
	return team.Preview{
		Organization: org, Team: p.OrganizationName, Email: p.Email, ExpiresAt: p.ExpiresAt, PasswordRequired: p.PasswordRequired,
	}, nil
}

// Accept implements team.Enrollment.
func (d *Directory) Accept(ctx context.Context, input team.Acceptance) (team.Accepted, error) {
	if err := input.Validate(); err != nil {
		return team.Accepted{}, err
	}
	if _, err := d.Preview(ctx, input.Token); err != nil {
		return team.Accepted{}, err
	}
	got, err := d.auth.AcceptInvitation(ctx, authclient.InvitationAcceptance{
		Token: input.Token, Name: strings.TrimSpace(input.Name), Password: input.Password,
	})
	if err != nil {
		return team.Accepted{}, onboardingError(err, "accept an invitation")
	}
	user, err := identity.ParseUserID(got.UserID)
	if err != nil {
		return team.Accepted{}, errx.Wrap(err, "iamkit: invitation accepted by someone without a valid id", errx.TypeExternal)
	}
	org, err := identity.ParseOrganizationID(got.OrganizationID)
	return team.Accepted{User: user, Organization: org}, errx.Wrap(err, "iamkit: organization without a valid id", errx.TypeExternal)
}

func errorIs(err error, t errx.Type) bool {
	var ex *errx.Error
	return errors.As(err, &ex) && ex.Type == t
}

// onboardingError keeps what the invitee can act on, such as the password
// policy.
func onboardingError(err error, what string) error {
	var ae *apierror.Error
	if !errors.As(err, &ae) {
		return mapError(err, what)
	}
	switch ae.HTTPStatus {
	case http.StatusUnauthorized, http.StatusNotFound:
		return team.ErrInvalidInvitation()
	case http.StatusBadRequest:
		out := errx.Validation(ae.Message)
		if ae.Code == apierror.CodePasswordPolicy {
			out = out.WithDetail("field", "password")
		}
		return out
	case http.StatusUnprocessableEntity:
		return errx.Business(ae.Message)
	case http.StatusTooManyRequests:
		return errx.Business("too many attempts: wait a minute and try again")
	default:
		return mapError(err, what)
	}
}
