package sessionview

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Commands are for the program that has the session.
type Commands interface {
	// Show passes an update to everyone looking. It is a Conflict when its view
	// is not the current one, or when the owner turned this off for the agent.
	Show(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID, update Update) error
}

// Queries let the owner look, and the program know that they do. They cover
// the connections of this replica.
type Queries interface {
	// Look starts a view of the agent's session with its latest entries. Any
	// agent that is not the owner's is NotFound, whoever asks. Everyone already
	// looking starts again too.
	Look(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID, entries int) (Viewing, error)
	// Attend tells what is wanted of an agent's session as it changes.
	Attend(tenant identity.TenantID, workspace identity.WorkspaceID) Attending
}

// Viewing is one connection of somebody looking.
type Viewing interface {
	// Ready receives when Take has something to return.
	Ready() <-chan struct{}
	// Take returns the updates that arrived and clears them.
	Take() []Update
	// Done is closed when the server is stopping, or when the connection fell
	// too far behind to go on.
	Done() <-chan struct{}
	// Close stops looking.
	Close()
}

// Attending is one program waiting to be asked.
type Attending interface {
	// Wanted is what has to be sent now.
	Wanted() Wanted
	// Changed receives when Wanted may return something else.
	Changed() <-chan struct{}
	// Close stops waiting.
	Close()
}
