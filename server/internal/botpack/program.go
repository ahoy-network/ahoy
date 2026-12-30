package botpack

import "github.com/ahoy-network/ahoy/server/internal/identity"

// Kind is what a program is. Its package says so with the name of its manifest.
type Kind = identity.ProgramKind

// Kinds.
const (
	KindBot       = identity.ProgramBot
	KindConnector = identity.ProgramConnector
)

func fileOf(k Kind) string {
	if k == KindConnector {
		return ConnectorFile
	}
	return ManifestFile
}

// Program is something that comes in a package and runs on a machine of the
// team: a bot, or a connector.
type Program struct {
	ID     identity.ProgramID
	Tenant identity.TenantID
	Kind   Kind
	Name   string
	Handle string          // how a log calls it
	Owner  identity.UserID // who answers for it
	// Away is that its owner is no longer in the team, so it does not run.
	Away bool
	// Gone is that it was deleted, and nothing of it has to be left.
	Gone bool
}
