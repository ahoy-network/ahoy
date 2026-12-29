package teamiamkit

import (
	"context"
	"errors"
	"net/http"

	"github.com/Abraxas-365/iamkit/sdk/apiclient"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/team"
)

func errNoRoles() error {
	return errx.Business("Ahoy does not know its roles in iamkit; run `ahoy-server bootstrap`")
}

// ignore drops an answer that says the change was already made.
func ignore(err error, code int) error {
	if status(err) == code {
		return nil
	}
	return err
}

// Found implements team.Administration.
func (d *Directory) Found(ctx context.Context, name string, owner identity.UserID) (identity.OrganizationID, error) {
	role := d.opts.Roles[permission.RoleOwner]
	if role == "" {
		return identity.OrganizationID{}, errNoRoles()
	}
	var org string
	err := d.ask(ctx, "create organizations", func(env apiclient.Environment) error {
		c, err := env.CreateOrganization(ctx, name)
		org = c.ID
		return err
	})
	if err != nil {
		return identity.OrganizationID{}, err
	}
	id, err := identity.ParseOrganizationID(org)
	if err != nil {
		return id, errx.Wrap(err, "iamkit: organization without a valid id", errx.TypeExternal)
	}
	err = d.ask(ctx, "give an organization its owner", func(env apiclient.Environment) error {
		if err := ignore(env.AddMember(ctx, apiclient.Membership{OrganizationID: org, UserID: owner.String()}), http.StatusConflict); err != nil {
			return err
		}
		return d.assign(ctx, env, org, owner, role)
	})
	if err != nil {
		return identity.OrganizationID{}, errors.Join(err, d.Close(context.WithoutCancel(ctx), id))
	}
	return id, nil
}

// Close implements team.Administration.
func (d *Directory) Close(ctx context.Context, organization identity.OrganizationID) error {
	active := false
	return d.ask(ctx, "close an organization", func(env apiclient.Environment) error {
		return ignore(env.UpdateOrganization(ctx, organization.String(), apiclient.OrganizationPatch{Active: &active}), http.StatusNotFound)
	})
}

// Rename implements team.Administration.
func (d *Directory) Rename(ctx context.Context, tenant identity.TenantID, name string) error {
	return d.call(ctx, tenant, "rename an organization", func(env apiclient.Environment, org string) error {
		return env.UpdateOrganization(ctx, org, apiclient.OrganizationPatch{Name: &name})
	})
}

// Colleagues implements team.Administration.
func (d *Directory) Colleagues(ctx context.Context, tenant identity.TenantID) ([]team.Colleague, error) {
	if len(d.roles) == 0 {
		return nil, errNoRoles()
	}
	var members []apiclient.Member
	var held []apiclient.RoleAssignmentView
	var in string
	err := d.call(ctx, tenant, "read members and roles", func(env apiclient.Environment, org string) (err error) {
		in = org
		if members, err = env.Members(ctx, org); err != nil {
			return err
		}
		held, err = env.RoleAssignments(ctx)
		return err
	})
	if err != nil {
		return nil, err
	}
	roles := map[string]string{} // user -> the first of permission.Roles they hold
	for _, r := range permission.Roles() {
		for _, h := range held {
			if h.OrganizationID == in && h.RoleID == d.opts.Roles[r.Name] && roles[h.UserID] == "" {
				roles[h.UserID] = r.Name
			}
		}
	}
	out := []team.Colleague{}
	for _, m := range members {
		if !m.Active {
			continue
		}
		id, err := identity.ParseUserID(m.UserID)
		if err != nil {
			return nil, errx.Wrap(err, "iamkit: member without a valid id", errx.TypeExternal)
		}
		out = append(out, team.Colleague{User: id, Name: m.UserName, Email: m.UserEmail, Role: roles[m.UserID]})
	}
	return out, nil
}

// SetRole implements team.Administration. The new role comes first, so that the
// person is never left without any.
func (d *Directory) SetRole(ctx context.Context, tenant identity.TenantID, user identity.UserID, role string) error {
	id := d.opts.Roles[role]
	if id == "" {
		return errNoRoles()
	}
	return d.call(ctx, tenant, "change roles", func(env apiclient.Environment, org string) error {
		if err := d.assign(ctx, env, org, user, id); err != nil {
			return err
		}
		return d.unassign(ctx, env, org, user, role)
	})
}

// assign gives someone a role of Ahoy, by its id, and the one apps ask for.
func (d *Directory) assign(ctx context.Context, env apiclient.Environment, org string, user identity.UserID, role string) error {
	for _, id := range d.withApps(role) {
		err := env.AssignRole(ctx, apiclient.RoleAssignment{OrganizationID: org, UserID: user.String(), RoleID: id})
		if err := ignore(err, http.StatusConflict); err != nil {
			return err
		}
	}
	return nil
}

// AllowApps gives someone who is in the team the role apps ask for, if they
// lack it: they may have come by an invitation from before there were apps, or
// from the identity provider's own console.
func (d *Directory) AllowApps(ctx context.Context, tenant identity.TenantID, user identity.UserID) error {
	if d.opts.AppsRole == "" {
		return nil
	}
	return d.call(ctx, tenant, "let someone use apps", func(env apiclient.Environment, org string) error {
		return ignore(env.AssignRole(ctx, apiclient.RoleAssignment{OrganizationID: org, UserID: user.String(), RoleID: d.opts.AppsRole}), http.StatusConflict)
	})
}

func (d *Directory) withApps(role string) []string {
	if d.opts.AppsRole == "" {
		return []string{role}
	}
	return []string{role, d.opts.AppsRole}
}

// unassign takes from someone every role of Ahoy but keep. Without one to keep,
// the one apps ask for goes too.
func (d *Directory) unassign(ctx context.Context, env apiclient.Environment, org string, user identity.UserID, keep string) error {
	gone := []string{}
	for name, id := range d.opts.Roles {
		if name != keep {
			gone = append(gone, id)
		}
	}
	if keep == "" && d.opts.AppsRole != "" {
		gone = append(gone, d.opts.AppsRole)
	}
	for _, id := range gone {
		err := env.UnassignRole(ctx, apiclient.RoleAssignment{OrganizationID: org, UserID: user.String(), RoleID: id})
		if err := ignore(err, http.StatusNotFound); err != nil {
			return err
		}
	}
	return nil
}

// Expel implements team.Administration. iamkit keeps the roles of whoever it
// removes, and would give them back if they returned.
func (d *Directory) Expel(ctx context.Context, tenant identity.TenantID, user identity.UserID) error {
	return d.call(ctx, tenant, "remove members", func(env apiclient.Environment, org string) error {
		if err := d.unassign(ctx, env, org, user, ""); err != nil {
			return err
		}
		return ignore(env.RemoveMember(ctx, org, user.String()), http.StatusNotFound)
	})
}
