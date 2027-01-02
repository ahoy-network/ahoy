package gatewaysvc

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/gateway"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/inbox"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// FromOwner returns the oldest of those items that the owner wrote to the agent
// in private. One that does not wait for the agent to end goes before the rest.
func (s *Service) FromOwner(ctx context.Context, c gateway.Connection, items []identity.InboxItemID) (*inbox.View, error) {
	if c.Machine.IsZero() || len(items) == 0 {
		return nil, nil
	}
	a, ok, err := s.Speaker(ctx, c)
	if err != nil || !ok {
		return nil, err
	}
	if err := s.require(ctx, a, permission.WorkspaceRead); err != nil {
		return nil, err
	}
	found, err := s.inbox.Read(ctx, a.Tenant, a.Owner, a.Workspace, items)
	if err != nil {
		return nil, err
	}
	var first *inbox.View
	for i := len(found) - 1; i >= 0; i-- {
		switch v := &found[i]; {
		case !fromOwner(a, *v):
		case v.Said.Steer:
			return v, nil
		case first == nil:
			first = v
		}
	}
	return first, nil
}

// fromOwner reports whether the owner of the agent wrote it, themselves, in the
// direct message of the two.
func fromOwner(a gateway.Agent, v inbox.View) bool {
	return v.Room.WithOwner(a.Participant()) && v.Said.By(room.Participant{User: a.Owner})
}

// Answer posts what the agent answered in its session.
func (s *Service) Answer(ctx context.Context, c gateway.Connection, input gateway.Answer) error {
	if err := input.Validate(); err != nil {
		return err
	}
	none := errx.NotFound("there is no such message of the owner to answer")
	if c.Machine.IsZero() {
		return none
	}
	a, ok, err := s.Speaker(ctx, c)
	if err != nil {
		return err
	}
	if !ok {
		return none
	}
	for _, p := range []permission.Permission{permission.WorkspaceWrite, permission.MessageSend} {
		if err := s.require(ctx, a, p); err != nil {
			return err
		}
	}
	found, err := s.inbox.Read(ctx, a.Tenant, a.Owner, a.Workspace, []identity.InboxItemID{input.Item})
	if err != nil {
		return err
	}
	if len(found) != 1 || !fromOwner(a, found[0]) {
		return none
	}
	if said := found[0].Said; message.Clean(input.Body) != "" {
		post := message.Post{Body: input.Body, Thread: said.Thread, ClientKey: gateway.AnswerKey(said.ID), Tool: a.Tool}
		if _, err := s.post(ctx, a, said.Room, post, false); err != nil {
			return err
		}
	}
	_, err = s.inboxCommands.Acknowledge(ctx, a.Tenant, a.Owner, a.Workspace, input.Item)
	return err
}
