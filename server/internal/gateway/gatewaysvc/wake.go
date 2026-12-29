package gatewaysvc

import (
	"context"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/draft"
	"github.com/ahoy-network/ahoy/server/internal/gateway"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/live"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/query"
)

// Wait returns what has to wake the agent of a session, as soon as there is
// something, or nothing once the time is up.
func (s *Service) Wait(ctx context.Context, c gateway.Connection, upTo time.Duration) (gateway.Waking, error) {
	// Listening starts before looking, so nothing falls between the two.
	heard, err := s.listen(ctx, c)
	if err != nil {
		return gateway.Waking{}, err
	}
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

// listen hears what happens to the owner in every team the credential serves:
// the session may go from one to another meanwhile. One the owner joins while it
// listens is heard the next time.
func (s *Service) listen(ctx context.Context, c gateway.Connection) (live.Subscription, error) {
	if !c.Tenant.IsZero() {
		return s.live.Subscribe(c.Owner, c.Tenant), nil
	}
	teams, err := s.places.Mine(ctx, c.Owner)
	if err != nil {
		return nil, err
	}
	tenants := make([]identity.TenantID, len(teams))
	for i, t := range teams {
		tenants[i] = t.Tenant
	}
	return s.live.Subscribe(c.Owner, tenants...), nil
}

// mayWake tells what can change the answer from what cannot: a message that is
// for the agent is heard as a change in the inbox.
func mayWake(s live.Signals) bool { return s.Sync || s.Inbox || s.Rooms || s.Agents }

func (s *Service) waking(ctx context.Context, c gateway.Connection) (gateway.Waking, error) {
	none := gateway.Waking{Heard: gateway.Heard{Items: []identity.InboxItemID{}}}
	a, ok, err := s.Speaker(ctx, c)
	if err != nil || !ok {
		return none, err
	}
	if err := s.share(ctx, a); err != nil {
		return none, err
	}
	page, err := s.inbox.Waking(ctx, a.Tenant, a.Owner, a.Workspace, a.Share.Place)
	if err != nil {
		return none, err
	}
	var asked query.Paginated[draft.Draft]
	if prepares(a) {
		asked, err = s.drafts.Waking(ctx, a.Tenant, a.Participant())
	}
	if err != nil || len(page.Items)+len(asked.Items) == 0 {
		return none, err
	}
	if err := s.require(ctx, a, permission.WorkspaceRead); err != nil {
		return none, err
	}
	out := gateway.Waking{Total: page.Page.Total + asked.Page.Total}
	for _, item := range page.Items {
		out.Items = append(out.Items, item.ID)
	}
	for _, d := range asked.Items {
		out.Drafts = append(out.Drafts, d.ID)
	}
	return out, nil
}

// Woken notes that the agent of a session was told of those things.
func (s *Service) Woken(ctx context.Context, c gateway.Connection, heard gateway.Heard) error {
	a, ok, err := s.Speaker(ctx, c)
	if err != nil || !ok {
		return err
	}
	return s.Deliver(ctx, a, heard)
}

// Deliver notes that the agent heard of those things.
func (s *Service) Deliver(ctx context.Context, a gateway.Agent, heard gateway.Heard) error {
	if err := s.require(ctx, a, permission.WorkspaceRead); err != nil {
		return err
	}
	if err := s.inboxCommands.Deliver(ctx, a.Tenant, a.Owner, a.Workspace, heard.Items); err != nil {
		return err
	}
	return s.drafting.Deliver(ctx, a.Tenant, a.Participant(), heard.Drafts)
}
