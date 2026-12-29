// Package teamiamkit implements the team ports on iamkit's scoped API, as
// Ahoy's service account.
package teamiamkit

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/Abraxas-365/iamkit/sdk/apiclient"
	"github.com/Abraxas-365/iamkit/sdk/apierror"
	"github.com/Abraxas-365/iamkit/sdk/authclient"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/team"
)

// renewBefore is how long before its expiry a token is replaced.
const renewBefore = time.Minute

// Teams tell which organization of iamkit each team is.
type Teams interface {
	Get(ctx context.Context, tenant identity.TenantID) (team.Team, error)
	FindByOrganization(ctx context.Context, organization identity.OrganizationID) (team.Team, error)
}

// Options locate the teams in iamkit.
type Options struct {
	URL         string
	Secret      string // of the service account (ik_svc_...); empty disables the directory
	Environment string
	Resource    string
	Teams       Teams
	Roles       map[string]string // role name -> iamkit role id
	AppsRole    string            // role that lets an app sign in as its holder; empty when none may
	HTTP        *http.Client
}

// Directory implements every port of team.
type Directory struct {
	opts  Options
	auth  *authclient.Client
	roles map[string][]permission.Permission // by iamkit role id
	now   func() time.Time

	mu      sync.Mutex
	token   string
	expires time.Time
}

var _ team.Directory = (*Directory)(nil)

// Permissions are the ones the service account needs on iamkit's API. The
// members ones cover invitations too.
func Permissions() []string {
	return []string{
		"iam:members:read", "iam:members:write", "iam:roles:read", "iam:roles:write", "iam:orgs:read", "iam:orgs:write",
		"iam:users:read", "iam:delivery:read",
	}
}

// New returns a Directory. It does not call iamkit.
func New(o Options) *Directory {
	if o.HTTP == nil {
		o.HTTP = &http.Client{Timeout: 10 * time.Second}
	}
	d := &Directory{
		opts: o, auth: authclient.New(o.URL, authclient.WithHTTPClient(o.HTTP)),
		roles: map[string][]permission.Permission{}, now: time.Now,
	}
	for _, r := range permission.Roles() {
		if id := o.Roles[r.Name]; id != "" {
			d.roles[id] = r.Permissions
		}
	}
	return d
}

// Standing returns the person's membership and the permissions of their roles.
func (d *Directory) Standing(ctx context.Context, tenant identity.TenantID, user identity.UserID) (team.Standing, error) {
	if len(d.roles) == 0 {
		return team.Standing{}, errNoRoles()
	}
	active, err := d.Active(ctx, tenant)
	if err != nil {
		return team.Standing{}, err
	}
	out := team.Standing{}
	for _, id := range active {
		out.Active = out.Active || id == user
	}
	if !out.Active {
		return out, nil
	}
	var held []apiclient.EffectiveRole
	var in string
	err = d.call(ctx, tenant, "read roles", func(env apiclient.Environment, org string) (err error) {
		in = org
		held, err = env.EffectiveRoles(ctx, user.String(), org)
		return err
	})
	if err != nil {
		return team.Standing{}, err
	}
	for _, r := range held {
		if !r.Granted || r.ResourceID != d.opts.Resource || r.OrganizationID != in {
			continue
		}
		for _, p := range d.roles[r.RoleID] {
			if !out.Has(p) {
				out.Permissions = append(out.Permissions, p)
			}
		}
	}
	return out, nil
}

// Active returns the active members of the team's organization.
func (d *Directory) Active(ctx context.Context, tenant identity.TenantID) ([]identity.UserID, error) {
	var members []apiclient.Member
	err := d.call(ctx, tenant, "read members", func(env apiclient.Environment, org string) (err error) {
		members, err = env.Members(ctx, org)
		return err
	})
	if err != nil {
		return nil, err
	}
	out := make([]identity.UserID, 0, len(members))
	for _, m := range members {
		if !m.Active {
			continue
		}
		id, err := identity.ParseUserID(m.UserID)
		if err != nil {
			return nil, errx.Wrap(err, "iamkit: member without a valid id", errx.TypeExternal)
		}
		out = append(out, id)
	}
	return out, nil
}

// call runs do for the team's organization.
func (d *Directory) call(ctx context.Context, tenant identity.TenantID, what string, do func(env apiclient.Environment, organization string) error) error {
	t, err := d.opts.Teams.Get(ctx, tenant)
	if err != nil {
		return err
	}
	return d.ask(ctx, what, func(env apiclient.Environment) error { return do(env, t.Organization.String()) })
}

// ask runs do with a valid token, once more with a new one when iamkit refuses
// it.
func (d *Directory) ask(ctx context.Context, what string, do func(apiclient.Environment) error) error {
	if d.opts.Secret == "" {
		return errx.Business("Ahoy has no iamkit service account; set AHOY_IAMKIT_SERVICE_ACCOUNT_SECRET or run `ahoy-server bootstrap`")
	}
	for attempt := 0; ; attempt++ {
		token, err := d.machineToken(ctx)
		if err != nil {
			return errx.Wrap(err, "iamkit: sign in as the service account", errx.TypeExternal)
		}
		client := apiclient.New(d.opts.URL, token, apiclient.WithHTTPClient(d.opts.HTTP))
		err = do(client.Environment(d.opts.Environment))
		if status(err) == http.StatusUnauthorized && attempt == 0 {
			d.forget(token)
			continue
		}
		return mapError(err, what)
	}
}

func (d *Directory) machineToken(ctx context.Context) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.token != "" && d.now().Before(d.expires.Add(-renewBefore)) {
		return d.token, nil
	}
	t, err := d.auth.MachineToken(ctx, d.opts.Secret)
	if err != nil {
		return "", err
	}
	d.token, d.expires = t.AccessToken, d.now().Add(time.Duration(t.ExpiresIn)*time.Second)
	return d.token, nil
}

func (d *Directory) forget(token string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.token == token {
		d.token = ""
	}
}

func status(err error) int {
	var ae *apierror.Error
	if errors.As(err, &ae) {
		return ae.HTTPStatus
	}
	return 0
}

func mapError(err error, what string) error {
	var known *errx.Error
	switch {
	case err == nil:
		return nil
	case errors.As(err, &known):
		return err
	case status(err) == http.StatusForbidden:
		return errx.Wrap(err, "iamkit: the service account may not "+what, errx.TypeExternal)
	default:
		return errx.Wrap(err, "iamkit: "+what, errx.TypeExternal)
	}
}
