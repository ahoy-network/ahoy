package gatewaysvc

import (
	"context"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/draft"
	"github.com/ahoy-network/ahoy/server/internal/gateway"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/live"
	"github.com/ahoy-network/ahoy/server/internal/notice"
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
	if err != nil {
		return none, err
	}
	calls, err := s.refused(ctx, a)
	if err != nil || len(page.Items)+len(asked.Items)+len(calls) == 0 {
		return none, err
	}
	if err := s.require(ctx, a, permission.WorkspaceRead); err != nil {
		return none, err
	}
	out := gateway.Waking{Total: page.Page.Total + asked.Page.Total + len(calls)}
	out.Calls = calls
	for _, item := range page.Items {
		out.Items = append(out.Items, item.ID)
	}
	for _, d := range asked.Items {
		out.Drafts = append(out.Drafts, d.ID)
	}
	return out, nil
}

// refused returns the calls whose owner said why not, which wake the agent unless
// it is paused.
func (s *Service) refused(ctx context.Context, a gateway.Agent) ([]identity.ConnectorCallID, error) {
	if !prepares(a) {
		return nil, nil
	}
	found, err := s.connectors.Decided(ctx, a.Tenant, a.Participant())
	if err != nil {
		return nil, err
	}
	var out []identity.ConnectorCallID
	for _, c := range found {
		if c.Tell == notice.TellWake {
			out = append(out, c.ID)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	w, err := s.workspaces.Get(ctx, a.Tenant, a.Owner, a.Workspace)
	if err != nil || w.Paused {
		return nil, err
	}
	return out, nil
}

// Decided returns what the owner of the agent did and it has not read.
func (s *Service) Decided(ctx context.Context, a gateway.Agent) (gateway.Decided, error) {
	if err := s.require(ctx, a, permission.WorkspaceRead); err != nil || !prepares(a) {
		return gateway.Decided{}, err
	}
	drafts, err := s.drafts.Decided(ctx, a.Tenant, a.Participant())
	if err != nil {
		return gateway.Decided{}, err
	}
	calls, err := s.connectors.Decided(ctx, a.Tenant, a.Participant())
	return gateway.Decided{Drafts: drafts, Calls: calls}, err
}

// Told notes that the agent read it.
func (s *Service) Told(ctx context.Context, a gateway.Agent, decided gateway.Decided) error {
	drafts, calls := make([]identity.DraftID, len(decided.Drafts)), make([]identity.ConnectorCallID, len(decided.Calls))
	for i, d := range decided.Drafts {
		drafts[i] = d.ID
	}
	for i, c := range decided.Calls {
		calls[i] = c.ID
	}
	if err := s.drafting.Told(ctx, a.Tenant, a.Participant(), drafts); err != nil {
		return err
	}
	return s.connectors.Heard(ctx, a.Tenant, a.Participant(), calls, true)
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
	if err := s.drafting.Deliver(ctx, a.Tenant, a.Participant(), heard.Drafts); err != nil {
		return err
	}
	return s.connectors.Heard(ctx, a.Tenant, a.Participant(), heard.Calls, false)
}
