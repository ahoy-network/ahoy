package gatewaysvc

import (
	"context"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/gateway"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/live"
	"github.com/ahoy-network/ahoy/server/internal/permission"
)

// Wait returns what has to wake the agent of a session, as soon as there is
// something, or nothing once the time is up.
func (s *Service) Wait(ctx context.Context, c gateway.Connection, upTo time.Duration) (gateway.Waking, error) {
	// Listening starts before looking, so nothing falls between the two.
	heard := s.live.Subscribe(c.Tenant, c.Owner)
	defer heard.Close()
	timeUp := time.NewTimer(upTo)
	defer timeUp.Stop()
	heard.Take()
	for {
		found, err := s.waking(ctx, c)
		if err != nil || found.Total > 0 {
			return found, err
		}
		for again := false; !again; {
			select {
			case <-heard.Ready():
				again = mayWake(heard.Take())
			case <-heard.Done():
				return found, nil
			case <-timeUp.C:
				return found, nil
			case <-ctx.Done():
				return found, ctx.Err()
			}
		}
	}
}

// mayWake tells what can change the answer from what cannot: a message that is
// for the agent is heard as a change in the inbox.
func mayWake(s live.Signals) bool { return s.Sync || s.Inbox || s.Rooms || s.Agents }

func (s *Service) waking(ctx context.Context, c gateway.Connection) (gateway.Waking, error) {
	none := gateway.Waking{Items: []identity.InboxItemID{}}
	a, ok, err := s.Speaker(ctx, c)
	if err != nil || !ok {
		return none, err
	}
	page, err := s.inbox.Waking(ctx, a.Tenant, a.Owner, a.Workspace)
	if err != nil || len(page.Items) == 0 {
		return none, err
	}
	if err := s.require(ctx, a, permission.WorkspaceRead); err != nil {
		return none, err
	}
	out := gateway.Waking{Items: make([]identity.InboxItemID, len(page.Items)), Total: page.Page.Total}
	for i, item := range page.Items {
		out.Items[i] = item.ID
	}
	return out, nil
}

// Woken notes that the agent of a session was told of those items.
func (s *Service) Woken(ctx context.Context, c gateway.Connection, items []identity.InboxItemID) error {
	a, ok, err := s.Speaker(ctx, c)
	if err != nil || !ok {
		return err
	}
	return s.Deliver(ctx, a, items)
}

// Deliver notes that the agent heard of those items.
func (s *Service) Deliver(ctx context.Context, a gateway.Agent, items []identity.InboxItemID) error {
	if err := s.require(ctx, a, permission.WorkspaceRead); err != nil {
		return err
	}
	return s.inboxCommands.Deliver(ctx, a.Tenant, a.Owner, a.Workspace, items)
}
