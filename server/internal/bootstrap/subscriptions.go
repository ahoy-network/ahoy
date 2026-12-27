package bootstrap

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/audit"
	"github.com/ahoy-network/ahoy/server/internal/auth"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/person"
)

// subscribe is the only place where one domain reacts to another: it turns
// the emitter's event into a command of the consumer.
func subscribe(bus *event.Bus, people person.Commands, trail audit.Commands) {
	event.SubscribeAll(bus, "audit.record", func(ctx context.Context, e event.Event) error {
		return trail.Record(ctx, audit.Entry{
			ID: e.ID, Tenant: e.Tenant,
			ActorTenant: e.Actor.Tenant, ActorUser: e.Actor.User, ActorWorkspace: e.Actor.Workspace,
			Action: e.Type, SubjectKind: e.Subject.Kind, SubjectID: e.Subject.ID, Summary: e.Summary, OccurredAt: e.OccurredAt,
		})
	})
	event.Subscribe(bus, auth.EventSignedIn, 1, "person.record_sign_in", func(ctx context.Context, e event.Event, p auth.SignedIn) error {
		return people.RecordSignIn(ctx, person.SignIn{
			Tenant: e.Tenant, User: p.User, Organization: p.Organization, Name: p.Name, Email: p.Email, At: e.OccurredAt,
		})
	})
}
