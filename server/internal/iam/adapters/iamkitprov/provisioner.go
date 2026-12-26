// Package iamkitprov provisions iamkit through its management SDK
// (sdk/iamclient). Every step is "find by name, else create, else converge",
// so Ensure is safe to run on every start.
package iamkitprov

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"

	"github.com/Abraxas-365/iamkit/sdk/apierror"
	"github.com/Abraxas-365/iamkit/sdk/iamclient"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/iam"
	"github.com/ahoy-network/ahoy/server/internal/permission"
)

// Provisioner implements iam.Provisioner.
type Provisioner struct{ client *iamclient.Client }

var _ iam.Provisioner = (*Provisioner)(nil)

// New returns a Provisioner for the iamkit at url using a management key.
func New(url, managementKey string, opts ...iamclient.Option) *Provisioner {
	return &Provisioner{client: iamclient.New(url, managementKey, opts...)}
}

func conflict(err error) bool {
	var ae *apierror.Error
	return errors.As(err, &ae) && ae.HTTPStatus == http.StatusConflict
}

func step(err error, what string) error {
	if err == nil {
		return nil
	}
	return errx.Wrap(err, "iamkit: "+what, errx.TypeExternal)
}

// Ensure converges iamkit to spec and returns the identifiers.
func (p *Provisioner) Ensure(ctx context.Context, spec iam.Spec) (iam.Result, error) {
	var res iam.Result
	var err error

	if res.ProjectID, err = p.project(ctx, spec.Project); err != nil {
		return res, err
	}
	if res.EnvironmentID, err = p.environment(ctx, res.ProjectID, spec.Environment); err != nil {
		return res, err
	}
	env := p.client.Environment(res.EnvironmentID)

	if res.OrganizationID, err = organization(ctx, env, spec.Organization); err != nil {
		return res, err
	}
	if res.ApplicationID, err = application(ctx, env, spec); err != nil {
		return res, err
	}
	if res.ResourceID, err = resource(ctx, env, spec); err != nil {
		return res, err
	}
	res.Audience = spec.Audience
	if err := env.BindResource(ctx, res.ApplicationID, res.ResourceID); err != nil && !conflict(err) {
		return res, step(err, "bind application to resource")
	}
	if res.Roles, err = roles(ctx, env, res.ResourceID, spec.Roles); err != nil {
		return res, err
	}
	if res.ClientID, err = oauthClient(ctx, env, res, spec); err != nil {
		return res, err
	}
	if spec.OwnerEmail != "" {
		if res.OwnerUserID, err = owner(ctx, env, res, spec); err != nil {
			return res, err
		}
	}
	return res, nil
}

func (p *Provisioner) project(ctx context.Context, name string) (string, error) {
	list, err := p.client.Projects(ctx)
	if err != nil {
		return "", step(err, "list projects")
	}
	for _, x := range list {
		if x.Name == name {
			return x.ID, nil
		}
	}
	c, err := p.client.CreateProject(ctx, name)
	return c.ID, step(err, "create project")
}

func (p *Provisioner) environment(ctx context.Context, project, name string) (string, error) {
	list, err := p.client.Environments(ctx, project)
	if err != nil {
		return "", step(err, "list environments")
	}
	for _, x := range list {
		if x.Name == name {
			return x.ID, nil
		}
	}
	c, err := p.client.CreateEnvironment(ctx, project, name)
	return c.ID, step(err, "create environment")
}

func organization(ctx context.Context, env iamclient.Environment, name string) (string, error) {
	list, err := env.Organizations(ctx)
	if err != nil {
		return "", step(err, "list organizations")
	}
	for _, x := range list {
		if x.Name == name {
			return x.ID, nil
		}
	}
	c, err := env.CreateOrganization(ctx, name)
	return c.ID, step(err, "create organization")
}

func sameSet(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	sort.Strings(a)
	sort.Strings(b)
	return slices.Equal(a, b)
}

func application(ctx context.Context, env iamclient.Environment, spec iam.Spec) (string, error) {
	list, err := env.Applications(ctx)
	if err != nil {
		return "", step(err, "list applications")
	}
	for _, x := range list {
		if x.Name != spec.Application {
			continue
		}
		if !sameSet(x.RedirectURIs, spec.RedirectURIs) {
			if err := env.UpdateApplication(ctx, x.ID, iamclient.ApplicationPatch{RedirectURIs: spec.RedirectURIs}); err != nil {
				return "", step(err, "update application redirect URIs")
			}
		}
		return x.ID, nil
	}
	c, err := env.CreateApplication(ctx, iamclient.Application{Name: spec.Application, RedirectURIs: spec.RedirectURIs})
	return c.ID, step(err, "create application")
}

func resource(ctx context.Context, env iamclient.Environment, spec iam.Spec) (string, error) {
	want := permission.Strings(namesOf(spec.Permissions))
	list, err := env.Resources(ctx)
	if err != nil {
		return "", step(err, "list resources")
	}
	id := ""
	for _, x := range list {
		if x.Audience != spec.Audience {
			continue
		}
		id = x.ID
		if !sameSet(x.Permissions, want) || x.Name != spec.ResourceName {
			if err := env.UpdateResource(ctx, x.ID, iamclient.ResourcePatch{Name: spec.ResourceName, Permissions: want}); err != nil {
				return "", step(err, "update resource permissions")
			}
		}
	}
	if id == "" {
		c, err := env.CreateResource(ctx, iamclient.Resource{
			Name: spec.ResourceName, Audience: spec.Audience, Prefix: permission.Prefix, Permissions: want,
		})
		if err != nil {
			return "", step(err, "create resource")
		}
		id = c.ID
	}
	descriptions := make([]iamclient.PermissionDescription, 0, len(spec.Permissions))
	for _, d := range spec.Permissions {
		descriptions = append(descriptions, iamclient.PermissionDescription{
			Permission: string(d.Name), Locale: "en", DisplayName: d.Label, Description: d.Label,
		})
	}
	if err := env.SetPermissionDescriptions(ctx, id, descriptions); err != nil {
		return "", step(err, "set permission descriptions")
	}
	return id, nil
}

func namesOf(ds []permission.Described) []permission.Permission {
	out := make([]permission.Permission, len(ds))
	for i, d := range ds {
		out[i] = d.Name
	}
	return out
}

func roles(ctx context.Context, env iamclient.Environment, resourceID string, want []permission.Role) (map[string]string, error) {
	list, err := env.Roles(ctx)
	if err != nil {
		return nil, step(err, "list roles")
	}
	existing := map[string]iamclient.Role{}
	for _, r := range list {
		if r.ResourceID == resourceID {
			existing[r.Name] = r
		}
	}
	ids := map[string]string{}
	for _, r := range want {
		perms := permission.Strings(r.Permissions)
		have, ok := existing[r.Name]
		if !ok {
			c, err := env.CreateRole(ctx, iamclient.Role{Name: r.Name, ResourceID: resourceID, Permissions: perms})
			if err != nil {
				return nil, step(err, "create role "+r.Name)
			}
			ids[r.Name] = c.ID
			continue
		}
		ids[r.Name] = have.ID
		if !sameSet(have.Permissions, perms) {
			if err := env.UpdateRole(ctx, have.ID, iamclient.Role{Name: r.Name, ResourceID: resourceID, Permissions: perms}); err != nil {
				return nil, step(err, "update role "+r.Name)
			}
		}
	}
	return ids, nil
}

var grantTypes = []string{"authorization_code", "refresh_token"}

func oauthClient(ctx context.Context, env iamclient.Environment, res iam.Result, spec iam.Spec) (string, error) {
	list, err := env.OAuthClients(ctx)
	if err != nil {
		return "", step(err, "list OAuth clients")
	}
	for _, c := range list {
		if c.ApplicationID != res.ApplicationID || c.ResourceID != res.ResourceID || !c.Public || c.System != "" {
			continue
		}
		hosted := true
		redirects, logout, origins, grants := spec.RedirectURIs, spec.PostLogoutRedirectURIs, spec.AllowedOrigins, grantTypes
		if !sameSet(c.RedirectURIs, redirects) || !sameSet(c.PostLogoutRedirectURIs, logout) ||
			!sameSet(c.AllowedOrigins, origins) || !sameSet(c.GrantTypes, grants) || !c.HostedLogin {
			err := env.UpdateOAuthClient(ctx, c.ID, iamclient.OAuthClientPatch{
				HostedLogin: &hosted, RedirectURIs: &redirects, PostLogoutRedirectURIs: &logout,
				AllowedOrigins: &origins, GrantTypes: &grants,
			})
			if err != nil {
				return "", step(err, "update OAuth client")
			}
		}
		return c.ID, nil
	}
	cred, err := env.CreateOAuthClient(ctx, iamclient.OAuthClient{
		ApplicationID: res.ApplicationID, ResourceID: res.ResourceID, RedirectURIs: spec.RedirectURIs,
		Public: true, HostedLogin: true, PostLogoutRedirectURIs: spec.PostLogoutRedirectURIs,
		AllowedOrigins: spec.AllowedOrigins, GrantTypes: grantTypes,
	})
	if err != nil {
		return "", step(err, "create OAuth client")
	}
	if cred.ClientID != "" {
		return cred.ClientID, nil
	}
	return cred.ID, nil
}

func owner(ctx context.Context, env iamclient.Environment, res iam.Result, spec iam.Spec) (string, error) {
	users, err := env.Users(ctx)
	if err != nil {
		return "", step(err, "list users")
	}
	id := ""
	for _, u := range users {
		if u.Email == spec.OwnerEmail {
			id = u.ID
		}
	}
	if id == "" {
		if spec.OwnerPassword == "" {
			return "", errx.Validation("owner password is required to create the owner user")
		}
		name := spec.OwnerName
		if name == "" {
			name = spec.OwnerEmail
		}
		c, err := env.CreateUser(ctx, iamclient.CreateUser{Email: spec.OwnerEmail, Name: name, Password: spec.OwnerPassword})
		if err != nil {
			return "", step(err, "create owner user")
		}
		id = c.ID
	}
	if err := env.AddMember(ctx, iamclient.Membership{OrganizationID: res.OrganizationID, UserID: id}); err != nil && !conflict(err) {
		return "", step(err, "add owner to organization")
	}
	roleID, ok := res.Roles[permission.RoleOwner]
	if !ok {
		return "", errx.Internal(fmt.Sprintf("role %q was not provisioned", permission.RoleOwner))
	}
	if err := env.AssignRole(ctx, iamclient.RoleAssignment{OrganizationID: res.OrganizationID, UserID: id, RoleID: roleID}); err != nil && !conflict(err) {
		return "", step(err, "assign owner role")
	}
	return id, nil
}
