package gatewaysvc

import (
	"context"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/gateway"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/live"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// asBot refuses whatever is not the key of a bot whose owner may still have it
// here. Only `ahoy bot` has one, and it keeps the access from its model.
func (s *Service) asBot(ctx context.Context, c gateway.Connection) error {
	refused := errx.Forbidden("only a bot is given tools")
	if c.Key.IsZero() {
		return refused
	}
	w, err := s.workspaces.Get(ctx, c.Tenant, c.Owner, c.Only)
	if err != nil {
		return err
	}
	if !w.Bot {
		return refused
	}
	_, err = s.standing(ctx, c.Tenant, c.Owner, permission.WorkspaceRead)
	return err
}

// Kit returns the tools that a bot was given once they are not have, or what
// they are when the time is up.
func (s *Service) Kit(ctx context.Context, c gateway.Connection, have string, ruled bool, upTo time.Duration) (bottool.Kit, error) {
	if err := s.asBot(ctx, c); err != nil {
		return bottool.Kit{}, err
	}
	// Listening starts before looking, so nothing falls between the two.
	heard, err := s.listen(ctx, c)
	if err != nil {
		return bottool.Kit{}, err
	}
	defer heard.Close()
	heard.Take()
	timeUp := time.NewTimer(upTo)
	defer timeUp.Stop()
	for {
		kit, err := s.kits.Kit(ctx, c.Tenant, c.Only, ruled)
		if err != nil {
			return kit, err
		}
		if kit.News {
			if err := s.told(ctx, c); err != nil {
				return kit, err
			}
		}
		if kit.Mark() != have {
			return kit, nil
		}
		for changed := false; !changed; {
			select {
			case <-heard.Ready():
				got := heard.Take()
				changed = got.Sync || got.Agents
			case <-heard.Done():
				return kit, nil
			case <-timeUp.C:
				return kit, nil
			case <-ctx.Done():
				return kit, ctx.Err()
			}
		}
	}
}

// Tried keeps how it went to a bot with one of its tools, and tells its owner
// when that is news.
func (s *Service) Tried(ctx context.Context, c gateway.Connection, report bottool.Report) error {
	if err := report.Validate(); err != nil {
		return err
	}
	if err := s.asBot(ctx, c); err != nil {
		return err
	}
	news, err := s.trying.Note(ctx, c.Tenant, c.Only, report)
	if err != nil || !news {
		return err
	}
	return s.told(ctx, c)
}

// AskTool leaves something for the owner of a bot to decide.
func (s *Service) AskTool(ctx context.Context, c gateway.Connection, ask bottool.Ask) error {
	if err := ask.Validate(); err != nil {
		return err
	}
	if err := s.asBot(ctx, c); err != nil {
		return err
	}
	m, err := s.messages.Get(ctx, c.Tenant, room.Participant{User: c.Owner, Workspace: c.Only}, ask.Room, ask.Message)
	if err != nil {
		return err
	}
	if !ask.Thread.IsZero() && ask.Thread != m.Thread && ask.Thread != m.ID {
		return errx.Validation("that message is not in that thread")
	}
	return s.trying.Ask(ctx, c.Tenant, c.Owner, c.Only, ask)
}

// StartTool lets a bot do what was approved, once.
func (s *Service) StartTool(ctx context.Context, c gateway.Connection, id identity.BotToolCallID) error {
	if err := s.asBot(ctx, c); err != nil {
		return err
	}
	return s.trying.Start(ctx, c.Tenant, c.Only, id)
}

// EndTool forgets what a bot went on with.
func (s *Service) EndTool(ctx context.Context, c gateway.Connection, id identity.BotToolCallID) error {
	if err := s.asBot(ctx, c); err != nil {
		return err
	}
	return s.trying.End(ctx, c.Tenant, c.Only, id)
}

// told makes the page of the owner look again, and the bot too.
func (s *Service) told(ctx context.Context, c gateway.Connection) error {
	return s.notices.Announce(ctx, live.Notice{Tenant: c.Tenant, Topic: live.TopicAgents, Users: []identity.UserID{c.Owner}})
}
