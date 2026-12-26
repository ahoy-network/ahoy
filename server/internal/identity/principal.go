package identity

import "github.com/ahoy-network/ahoy/server/internal/permission"

// Principal is the authenticated caller as the rest of Ahoy sees it. It is
// built by the auth module from a verified token; no IAM SDK type leaks past
// that boundary.
type Principal struct {
	User         UserID
	Organization OrganizationID
	Tenant       TenantID
	Session      SessionID // zero for bearer-token callers (API/MCP clients)
	Email        string
	Name         string
	Permissions  []permission.Permission
}

// Has reports whether the principal holds the permission.
func (p Principal) Has(perm permission.Permission) bool {
	for _, held := range p.Permissions {
		if held == perm {
			return true
		}
	}
	return false
}
