package gatewaysvc

import (
	"context"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/gateway"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/live"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/sessionview"
)

// shows refuses a workspace key unless it is of a bot: with it an agent alone,
// without its person's machine, could tell the owner what it likes of a session.
// `ahoy bot` keeps the key of a bot from its agent.
func (s *Service) shows(ctx context.Context, c gateway.Connection) error {
	refused := errx.Forbidden("only a machine or a bot shows its sessions")
	switch {
	case !c.Machine.IsZero():
		return nil
	case c.Key.IsZero():
		return refused
	}
	w, err := s.workspaces.Get(ctx, c.Tenant, c.Owner, c.Only)
	if err != nil {
		return err
	}
	if !w.Bot {
		return refused
	}
	return nil
}

// Watched returns what is wanted of a session once it is not have, or what it
// is when the time is up.
func (s *Service) Watched(ctx context.Context, c gateway.Connection, have identity.SessionViewID, upTo time.Duration) (sessionview.Wanted, error) {
	if err := s.shows(ctx, c); err != nil {
		return sessionview.Wanted{}, err
	}
	// The session may enter or leave a workspace meanwhile.
	heard, err := s.listen(ctx, c)
	if err != nil {
		return sessionview.Wanted{}, err
	}
	defer heard.Close()
	heard.Take()
	timeUp := time.NewTimer(upTo)
	defer timeUp.Stop()
	for {
		wanted, again, err := s.watched(ctx, c, have, heard, timeUp.C)
		if err != nil || !again {
			return wanted, err
		}
	}
}

// watched is Watched for as long as the session stays where it is. It reports
// true when that may have changed.
func (s *Service) watched(ctx context.Context, c gateway.Connection, have identity.SessionViewID, heard live.Subscription, timeUp <-chan time.Time) (sessionview.Wanted, bool, error) {
	none := sessionview.Wanted{}
	a, ok, err := s.Speaker(ctx, c)
	if err != nil {
		return none, false, err
	}
	var changed <-chan struct{} // of a session in no workspace, never
	now := func() sessionview.Wanted { return none }
	if ok {
		at := s.watching.Attend(a.Tenant, a.Workspace)
		defer at.Close()
		changed, now = at.Changed(), at.Wanted
	}
	for {
		wanted := now()
		if wanted.View != have {
			if !wanted.View.IsZero() {
				if err := s.require(ctx, a, permission.WorkspaceRead); err != nil {
					return none, false, err
				}
			}
			return wanted, false, nil
		}
		select {
		case <-changed:
		case <-heard.Ready():
			if got := heard.Take(); got.Sync || got.Agents {
				return none, true, nil
			}
		case <-heard.Done():
			return wanted, false, nil
		case <-timeUp:
			return wanted, false, nil
		case <-ctx.Done():
			return none, false, ctx.Err()
		}
	}
}

// Show passes an update of a session to its owner, who is looking.
func (s *Service) Show(ctx context.Context, c gateway.Connection, update sessionview.Update) error {
	if err := update.Validate(); err != nil {
		return err
	}
	if err := s.shows(ctx, c); err != nil {
		return err
	}
	if !c.Machine.IsZero() && update.OfBot() {
		return errx.Validation("a machine does not send what its agent thinks, nor what its tools ran or returned")
	}
	a, ok, err := s.Speaker(ctx, c)
	if err != nil {
		return err
	}
	if !ok {
		return errx.Conflict("this session is in no workspace")
	}
	update.Place = a.Share.Place
	return s.showing.Show(ctx, a.Tenant, a.Owner, a.Workspace, update)
}
