package iamkitprov

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Abraxas-365/iamkit/sdk/iamclient"
	"github.com/ahoy-network/ahoy/server/internal/iam"
	"github.com/ahoy-network/ahoy/server/internal/permission"
)

const (
	// appsPrefix is the prefix of the resource apps ask for. iamkit keeps one
	// per address and never frees a prefix, so after a change of address the
	// next one is numbered.
	appsPrefix = permission.Prefix + "-mcp"
	appsAction = ":connect"
	appsRole   = "app"
	// pageMax is the most iamkit lists at once.
	pageMax = 100
)

// tooFast is how long to wait when iamkit asks for fewer requests a minute.
const (
	tooFast      = 15 * time.Second
	tooFastTries = 6
)

// agreement is what a person reads before they let an app in.
var agreement = []iamclient.PermissionDescription{
	{Locale: "en", DisplayName: "Read and write in Ahoy as your agent", Description: "In the server you signed in to, and never more than you can do there."},
	{Locale: "es", DisplayName: "Leer y escribir en Ahoy como tu agente", Description: "En el server al que entraste, y nunca más de lo que tú puedes hacer ahí."},
}

// apps registers the address apps connect to, and lets everyone who has a role
// of Ahoy use it.
func apps(ctx context.Context, env iamclient.Environment, res iam.Result, spec iam.AppsSpec) (iam.Apps, error) {
	list, err := env.Resources(ctx)
	if err != nil {
		return iam.Apps{}, step(err, "list resources")
	}
	out := iam.Apps{Audience: spec.Audience}
	if out.ResourceID, out.Permission, err = appsResource(ctx, env, list, spec.Audience, spec.Name); err != nil {
		return iam.Apps{}, err
	}
	if err := env.BindResource(ctx, res.ApplicationID, out.ResourceID); err != nil && !conflict(err) {
		return iam.Apps{}, step(err, "bind application to the resource of apps")
	}
	ids, err := roles(ctx, env, out.ResourceID, []permission.Role{{Name: appsRole, Permissions: []permission.Permission{permission.Permission(out.Permission)}}})
	if err != nil {
		return iam.Apps{}, err
	}
	out.RoleID = ids[appsRole]
	protected, err := protect(ctx, env, res.ApplicationID, out, list, spec)
	if err != nil {
		return iam.Apps{}, err
	}
	if err := admit(ctx, env, protected, spec.Clients); err != nil {
		return iam.Apps{}, err
	}
	return out, enroll(ctx, env, res.Roles, out.RoleID)
}

// appsResource returns the resource of an address and its only permission.
func appsResource(ctx context.Context, env iamclient.Environment, list []iamclient.Resource, audience, name string) (id, perm string, err error) {
	taken := map[string]bool{}
	prefix := ""
	for _, r := range list {
		taken[r.Prefix] = true
		if r.Audience != audience {
			continue
		}
		id, prefix = r.ID, r.Prefix
		perm = prefix + appsAction
		if r.Name != name || !sameSet(r.Permissions, []string{perm}) {
			if err := env.UpdateResource(ctx, id, iamclient.ResourcePatch{Name: name, Permissions: []string{perm}}); err != nil {
				return "", "", step(err, "update the resource of apps")
			}
		}
	}
	if id == "" {
		prefix = appsPrefix
		for n := 2; taken[prefix]; n++ {
			prefix = fmt.Sprintf("%s-%d", appsPrefix, n)
		}
		perm = prefix + appsAction
		c, err := env.CreateResource(ctx, iamclient.Resource{Name: name, Audience: audience, Prefix: prefix, Permissions: []string{perm}})
		if err != nil {
			return "", "", step(err, "create the resource of apps")
		}
		id = c.ID
	}
	words := slices.Clone(agreement)
	for i := range words {
		words[i].Permission = perm
	}
	return id, perm, step(env.SetPermissionDescriptions(ctx, id, words), "describe the permission of apps")
}

// protect makes iamkit issue tokens for the address, and stops it from doing so
// for the ones Ahoy had before.
func protect(ctx context.Context, env iamclient.Environment, application string, a iam.Apps, resources []iamclient.Resource, spec iam.AppsSpec) (string, error) {
	idle, lifetime := int64(spec.Idle.Seconds()), int64(spec.Lifetime.Seconds())
	policy, err := env.ProtectedResourcePolicy(ctx)
	if err != nil {
		return "", step(err, "read the policy of apps")
	}
	if policy.MaxIdleTTLSeconds < idle || policy.MaxLifetimeTTLSeconds < lifetime {
		policy.MaxIdleTTLSeconds, policy.MaxLifetimeTTLSeconds = max(policy.MaxIdleTTLSeconds, idle), max(policy.MaxLifetimeTTLSeconds, lifetime)
		if _, err := env.SetProtectedResourcePolicy(ctx, policy); err != nil {
			return "", step(err, "set the policy of apps")
		}
	}
	list, err := env.ProtectedResources(ctx)
	if err != nil {
		return "", step(err, "list protected resources")
	}
	former := map[string]bool{}
	for _, r := range resources {
		former[r.ID] = r.ID != a.ResourceID && (r.Prefix == appsPrefix || strings.HasPrefix(r.Prefix, appsPrefix+"-"))
	}
	var have iamclient.ProtectedResource
	on, off := true, false
	for _, p := range list {
		switch {
		case p.ResourceID == a.ResourceID:
			have = p
		case former[p.ResourceID] && p.Active:
			if _, err := env.UpdateProtectedResource(ctx, p.ID, iamclient.ProtectedResourceUpdate{Active: &off}); err != nil {
				return "", step(err, "close the former address of apps")
			}
		}
	}
	scopes := []string{a.Permission}
	if have.ID == "" {
		have, err = env.CreateProtectedResource(ctx, iamclient.ProtectedResourceCreate{
			ApplicationID: application, ResourceID: a.ResourceID, Name: spec.Name, DefaultScopes: scopes, IdleTTLSeconds: idle, MaxTTLSeconds: lifetime,
		})
		if err != nil {
			return "", step(err, "protect the address of apps")
		}
	}
	allowlist, perUser := iamclient.ClientAdmissionAllowlist, iamclient.ConsentModePerUser
	if have.Active && have.AllowClientMetadata && !have.AllowDynamicRegistration && have.ClientAdmission == allowlist && have.ConsentMode == perUser && have.Name == spec.Name &&
		sameSet(have.DefaultScopes, scopes) && have.IdleTTLSeconds == idle && have.MaxTTLSeconds == lifetime {
		return have.ID, nil
	}
	// Without default scopes, whoever asks for none gets a token that the
	// person never agreed to.
	_, err = env.UpdateProtectedResource(ctx, have.ID, iamclient.ProtectedResourceUpdate{
		Name: &spec.Name, DefaultScopes: &scopes, IdleTTLSeconds: &idle, MaxTTLSeconds: &lifetime, Active: &on,
		AllowClientMetadata: &on, AllowDynamicRegistration: &off, ClientAdmission: &allowlist, ConsentMode: &perUser,
	})
	return have.ID, step(err, "set up the address of apps")
}

// admit lets in the apps Ahoy knows. One the operator let in stays.
func admit(ctx context.Context, env iamclient.Environment, protected string, clients []string) error {
	have, err := env.OAuthClientAllowlist(ctx, protected, iamclient.Page{Limit: pageMax})
	if err != nil {
		return step(err, "list the apps let in")
	}
	for _, c := range clients {
		if slices.ContainsFunc(have.Items, func(e iamclient.AllowlistEntry) bool {
			return e.Preset == c && e.ProtectedResourceID != nil && *e.ProtectedResourceID == protected
		}) {
			continue
		}
		if _, err := env.ApplyOAuthClientPreset(ctx, iamclient.PresetApply{Preset: c, ProtectedResourceID: &protected}); err != nil && !conflict(err) {
			return step(err, "let in "+c)
		}
	}
	return nil
}

// enroll gives the role of apps to everyone who has one of Ahoy. The server
// gives it to whoever comes later.
func enroll(ctx context.Context, env iamclient.Environment, ours map[string]string, role string) error {
	held, err := env.RoleAssignments(ctx)
	if err != nil {
		return step(err, "list role assignments")
	}
	type seat struct{ organization, user string }
	has := map[seat]bool{}
	for _, h := range held {
		if h.RoleID == role {
			has[seat{h.OrganizationID, h.UserID}] = true
		}
	}
	mine := map[string]bool{}
	for _, id := range ours {
		mine[id] = true
	}
	for _, h := range held {
		at := seat{h.OrganizationID, h.UserID}
		if !mine[h.RoleID] || has[at] {
			continue
		}
		if err := patiently(ctx, func() error {
			return env.AssignRole(ctx, iamclient.RoleAssignment{OrganizationID: at.organization, UserID: at.user, RoleID: role})
		}); err != nil && !conflict(err) {
			return step(err, "let a member use apps")
		}
		has[at] = true
	}
	return nil
}

// patiently repeats what iamkit refuses because of how many requests it got in
// the last minute.
func patiently(ctx context.Context, do func() error) error {
	err := do()
	for try := 0; try < tooFastTries && status(err) == http.StatusTooManyRequests; try++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(tooFast):
		}
		err = do()
	}
	return err
}
