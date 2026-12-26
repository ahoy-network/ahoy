// Package iam is the provisioning domain: making sure the identity provider
// (iamkit) knows Ahoy - its application, API resource, permission catalog,
// roles and OAuth client - idempotently, from the single catalog in package
// permission. Running it twice changes nothing.
package iam

import "github.com/ahoy-network/ahoy/server/internal/permission"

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

	// Owner is an optional first owner (dev/demo); empty email skips it.
	OwnerEmail    string
	OwnerPassword string
	OwnerName     string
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
}
