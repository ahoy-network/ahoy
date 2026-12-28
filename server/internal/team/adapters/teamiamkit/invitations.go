package teamiamkit

import (
	"context"
	"errors"
	"net/http"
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
	_ team.Invitations = (*Directory)(nil)
	_ team.Enrollment  = (*Directory)(nil)
)

// Invite implements team.Invitations.
func (d *Directory) Invite(ctx context.Context, tenant identity.TenantID, email string) (team.Invited, error) {
	role := d.opts.Roles[permission.RoleMember]
	if role == "" {
		return team.Invited{}, errNoRoles()
	}
	var out team.Invited
	err := d.call(ctx, tenant, "invite people", func(env apiclient.Environment, org string) error {
		issued, err := env.Invite(ctx, org, apiclient.InvitationInput{Email: email, RoleIDs: []string{role}})
		if status(err) == http.StatusConflict {
			return pending(ctx, env, org, email, &out)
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
		out = team.Invited{
			ID: issued.ID, Token: issued.Token, ExpiresAt: issued.ExpiresAt, Delivery: team.Delivery(issued.Delivery),
		}
		return nil
	})
	return out, err
}

// pending finds the open invitation of an email iamkit refuses to invite. When
// there is none, the person is in the team.
func pending(ctx context.Context, env apiclient.Environment, org, email string, out *team.Invited) error {
	open, err := env.Invitations(ctx, org, "pending")
	if err != nil {
		return err
	}
	for _, inv := range open {
		if strings.EqualFold(inv.Email, email) {
			*out = team.Invited{ID: inv.ID, ExpiresAt: inv.ExpiresAt, Delivery: team.DeliveryPending}
			return nil
		}
	}
	return errx.Conflict("this person is already in the team: add them from the list, or send them a link").WithDetail("field", "email")
}

// Revoke implements team.Invitations.
func (d *Directory) Revoke(ctx context.Context, tenant identity.TenantID, id string) error {
	return d.call(ctx, tenant, "revoke invitations", func(env apiclient.Environment, org string) error {
		err := env.RevokeInvitation(ctx, org, id)
		if s := status(err); s == http.StatusNotFound || s == http.StatusUnprocessableEntity {
			return nil // unknown, or accepted
		}
		return err
	})
}

// AcceptedBy implements team.Invitations.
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
		Team: p.OrganizationName, Email: p.Email, ExpiresAt: p.ExpiresAt, PasswordRequired: p.PasswordRequired,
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
