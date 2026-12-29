// Package iam is the provisioning domain: making sure the identity provider
// (iamkit) knows Ahoy - its application, API resource, permission catalog,
// roles and OAuth client - idempotently, from the single catalog in package
// permission. Running it twice changes nothing.
package iam

import (
	"maps"
	"slices"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/permission"
)

// Spec is what must exist in the identity provider.
type Spec struct {
	Project      string
	Environment  string
	Organization string
	Application  string
	Audience     string // API resource audience (immutable once created)
	ResourceName string

	RedirectURIs           []string // OAuth callback(s)
	PostLogoutRedirectURIs []string
	AllowedOrigins         []string

	Permissions []permission.Described
	Roles       []permission.Role

	Brand Brand

	// Apps is the MCP endpoint, where apps such as Claude sign in as a person.
	// Nil offers it to none.
	Apps *AppsSpec

	// Owner is an optional first owner (dev/demo); empty email skips it.
	OwnerEmail    string
	OwnerPassword string
	OwnerName     string

	// ServiceAccount is the account the server acts with. Nil leaves accounts
	// alone: the server gets one from its configuration.
	ServiceAccount *ServiceAccountSpec
}

// AppsSpec is a resource that apps of others reach on behalf of a person, once
// that person has agreed.
type AppsSpec struct {
	Audience string // the address people give to the app, in canonical form; immutable once created
	Name     string // what the page where they agree calls it
	Clients  []string
	Idle     time.Duration // without use, after which the app signs in again
	Lifetime time.Duration // after which it does whatever its use
}

// Apps is what an app needs to be let in. The zero value is of an installation
// that offers it to none.
type Apps struct {
	Audience   string `json:"audience,omitempty"`
	ResourceID string `json:"resource_id,omitempty"`
	// Permission opens the door and allows nothing: what the person may do is
	// asked on each call. RoleID is the role with it, which everyone has.
	Permission string `json:"permission,omitempty"`
	RoleID     string `json:"role_id,omitempty"`
}

// ServiceAccountSpec is an account with permissions on the identity provider's
// own API.
type ServiceAccountSpec struct {
	Name        string
	Permissions []string
}

// ServiceAccount is a provisioned account. Secret is empty when it was lost,
// e.g. because the session secret that sealed it changed.
type ServiceAccount struct {
	ID     string `json:"id,omitempty"`
	Secret string `json:"-"`
}

// Result holds the identifiers Ahoy needs at runtime.
type Result struct {
	ProjectID      string            `json:"project_id"`
	EnvironmentID  string            `json:"environment_id"`
	OrganizationID string            `json:"organization_id"`
	ApplicationID  string            `json:"application_id"`
	ResourceID     string            `json:"resource_id"`
	ClientID       string            `json:"client_id"`
	Audience       string            `json:"audience"`
	Roles          map[string]string `json:"roles"`
	OwnerUserID    string            `json:"owner_user_id,omitempty"`
	ServiceAccount ServiceAccount    `json:"service_account"`
	Apps           Apps              `json:"apps"`

	// Grants is the catalog that was registered (see Spec.Grants).
	Grants map[string][]string `json:"grants"`
}

// Grants returns the permissions of each role, sorted. The owner role holds
// the whole catalog, so any change to permissions or roles shows here.
func (s Spec) Grants() map[string][]string {
	out := make(map[string][]string, len(s.Roles))
	for _, r := range s.Roles {
		names := permission.Strings(r.Permissions)
		slices.Sort(names)
		out[r.Name] = names
	}
	return out
}

// CheckCatalog fails when the identity provider was provisioned with another
// permission catalog than spec's: tokens would lack new permissions, or keep
// removed ones.
func (r Result) CheckCatalog(spec Spec) error {
	if maps.EqualFunc(r.Grants, spec.Grants(), slices.Equal) {
		return nil
	}
	return errx.Business("iamkit still has the permission catalog of another Ahoy version; run `ahoy-server bootstrap` with a valid management key")
}
