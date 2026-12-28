// Package iam is the provisioning domain: making sure the identity provider
// (iamkit) knows Ahoy - its application, API resource, permission catalog,
// roles and OAuth client - idempotently, from the single catalog in package
// permission. Running it twice changes nothing.
package iam

import (
	"maps"
	"slices"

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

	// Owner is an optional first owner (dev/demo); empty email skips it.
	OwnerEmail    string
	OwnerPassword string
	OwnerName     string

	// ServiceAccount is the account the server acts with. Nil leaves accounts
	// alone: the server gets one from its configuration.
	ServiceAccount *ServiceAccountSpec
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
