package gatewaysvc

import (
	"context"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/botturn"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/gateway"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// placeOf is the environment of a bot. One that runs somewhere else has one.
func placeOf(c gateway.Connection) int { return max(c.Share.Place, 1) }

// Turn returns whose turn it is in the environment of a bot once it is not have,
// or what it is when the time is up.
func (s *Service) Turn(ctx context.Context, c gateway.Connection, run botturn.Run, have string, upTo time.Duration) (botturn.Standing, error) {
	if err := run.Validate(); err != nil {
		return botturn.Standing{}, err
	}
	if err := s.asBot(ctx, c); err != nil {
		return botturn.Standing{}, err
	}
	// Listening starts before looking, so nothing falls between the two.
	heard, err := s.listen(ctx, c)
	if err != nil {
		return botturn.Standing{}, err
	}
	defer heard.Close()
	heard.Take()
	timeUp := time.NewTimer(upTo)
	defer timeUp.Stop()
	for {
		now, err := s.turning.Follow(ctx, c.Tenant, c.Only, placeOf(c), run)
		if err != nil || now.Mark() != have {
			return now, err
		}
		// Nobody tells when a turn ends by itself.
		var ends <-chan time.Time
		if !now.Until.IsZero() {
			t := time.NewTimer(time.Until(now.Until) + 10*time.Millisecond)
			defer t.Stop()
			ends = t.C
		}
		for changed := false; !changed; {
			select {
			case <-heard.Ready():
				got := heard.Take()
				changed = got.Sync || got.Agents
			case <-ends:
				changed = true
			case <-heard.Done():
				return now, nil
			case <-timeUp.C:
				return now, nil
			case <-ctx.Done():
				return now, ctx.Err()
			}
		}
	}
}

// StoppedTurn gives the turn to the person, as the bot stopped.
func (s *Service) StoppedTurn(ctx context.Context, c gateway.Connection, run botturn.Run) error {
	if err := run.Validate(); err != nil {
		return err
	}
	if err := s.asBot(ctx, c); err != nil {
		return err
	}
	return s.turning.Stopped(ctx, c.Tenant, c.Only, placeOf(c), run)
}

// AskTurn leaves something for the person in charge to do with their own hands.
func (s *Service) AskTurn(ctx context.Context, c gateway.Connection, ask botturn.NewAsk) error {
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
	return s.turning.Ask(ctx, c.Tenant, c.Only, placeOf(c), ask)
}

// HeardTurn forgets an answer that a bot goes on with.
func (s *Service) HeardTurn(ctx context.Context, c gateway.Connection, id identity.BotAskID) error {
	if err := s.asBot(ctx, c); err != nil {
		return err
	}
	return s.turning.Heard(ctx, c.Tenant, c.Only, id)
}
