package contextdoc

import (
	"fmt"

	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// EventChanged does not carry the text: events are copied to the audit log,
// which more people may read.
const EventChanged = "context.changed"

// Changed v1. Either Room or Workspace, with its Owner, is set. Add fields
// freely; renaming or removing one means v2.
type Changed struct {
	Room         identity.RoomID      `json:"room"`
	Workspace    identity.WorkspaceID `json:"workspace"`
	Owner        identity.UserID      `json:"owner"`
	Section      Section              `json:"section"`
	Version      int64                `json:"version"`
	RevertedFrom int64                `json:"reverted_from"`
}

// NewChanged is published when v becomes the current version of its section in doc.
func NewChanged(doc Doc, v Version, a Access) event.Event {
	summary := fmt.Sprintf("Changed the %s section of %s", v.Section, a.Label)
	if v.RevertedFrom != 0 {
		summary = fmt.Sprintf("Brought back version %d of the %s section of %s", v.RevertedFrom, v.Section, a.Label)
	}
	subject := event.Subject{Kind: "room", ID: doc.Room.String()}
	if doc.Room.IsZero() {
		subject = event.Subject{Kind: "workspace", ID: doc.Workspace.String()}
	}
	by := event.Actor{Tenant: v.Author.Tenant, User: v.Author.User, Workspace: v.Author.Workspace}
	return event.New(EventChanged, 1, doc.Tenant, by, subject, summary, v.CreatedAt, Changed{
		Room: doc.Room, Workspace: doc.Workspace, Owner: a.Owner, Section: v.Section, Version: v.Number, RevertedFrom: v.RevertedFrom,
	})
}
