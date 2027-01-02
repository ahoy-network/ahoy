// Package botturnsvc implements botturn.Commands and botturn.Queries.
package botturnsvc

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/botturn"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

// Deps are what the service needs.
type Deps struct {
	Repository botturn.Repository
	Packages   botpack.Queries
	Workspaces workspace.Queries
	Tx         txn.Runner
	Events     event.Publisher
}

// Service orchestrates the use cases of turns.
type Service struct {
	repo       botturn.Repository
	packages   botpack.Queries
	workspaces workspace.Queries
	tx         txn.Runner
	events     event.Publisher
	now        func() time.Time
}

var (
	_ botturn.Commands = (*Service)(nil)
	_ botturn.Queries  = (*Service)(nil)
)

// New builds the service.
func New(d Deps) *Service {
	return &Service{
		repo: d.Repository, packages: d.Packages, workspaces: d.Workspaces, tx: d.Tx, events: d.Events,
		now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
	}
}

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

func isType(err error, t errx.Type) bool {
	var e *errx.Error
	return errx.As(err, &e) && e.Type == t
}

func noTurns() error { return errx.NotFound("this bot has nothing that is used by turns") }

// rules says how the turns of a bot are, and how many environments it has.
func (s *Service) rules(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID) (botpack.Turns, int, error) {
	setup, err := s.packages.Of(ctx, tenant, identity.ProgramOf(bot))
	if err != nil {
		return botpack.Turns{}, 0, err
	}
	turns, ok := setup.Turns()
	if !ok {
		return turns, 0, noTurns()
	}
	_, places := setup.AtOnce()
	return turns, places, nil
}

// turn returns one as it was written. One that nobody took is of the bot.
func (s *Service) turn(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID, place int) (botturn.Turn, error) {
	all, err := s.repo.Turns(ctx, tenant, bot)
	if err != nil {
		return botturn.Turn{}, err
	}
	if i := slices.IndexFunc(all, func(t botturn.Turn) bool { return t.Place == place }); i >= 0 {
		return all[i], nil
	}
	return botturn.Turn{Tenant: tenant, Bot: bot, Place: place, State: botturn.StateBot}, nil
}

// change does something with a turn under the lock. What time ended is kept also
// when the change is refused, so the bot hears of it.
func (s *Service) change(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID, place int, do func(context.Context, botturn.Turn) (botturn.Turn, error)) (botturn.Turn, error) {
	var out botturn.Turn
	var refused error
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Lock(ctx, tenant); err != nil {
			return err
		}
		was, err := s.turn(ctx, tenant, bot, place)
		if err != nil {
			return err
		}
		out, err = do(ctx, was)
		if isType(err, errx.TypeConflict) {
			out, refused = was.Now(s.now()), err
		} else if err != nil {
			return err
		}
		if out.Revision == was.Revision {
			return nil
		}
		if err := s.repo.SaveTurn(ctx, out); err != nil {
			return err
		}
		return s.events.Publish(ctx, botturn.NewMoved(out, s.now()))
	})
	return out, cmp.Or(err, refused)
}

// mine checks that someone is in charge of a bot that has that environment.
func (s *Service) mine(ctx context.Context, tenant identity.TenantID, owner identity.UserID, bot identity.WorkspaceID, place int) (botpack.Turns, error) {
	if _, err := s.workspaces.Get(ctx, tenant, owner, bot); err != nil {
		return botpack.Turns{}, err
	}
	rules, places, err := s.rules(ctx, tenant, bot)
	if err == nil && (place < 1 || place > places) {
		err = noTurns()
	}
	return rules, err
}

// Take implements botturn.Commands.
func (s *Service) Take(ctx context.Context, tenant identity.TenantID, owner identity.UserID, bot identity.WorkspaceID, place int) (botturn.Turn, error) {
	rules, err := s.mine(ctx, tenant, owner, bot, place)
	if err != nil {
		return botturn.Turn{}, err
	}
	return s.change(ctx, tenant, bot, place, func(_ context.Context, t botturn.Turn) (botturn.Turn, error) {
		return t.Take(owner, rules.Minutes, s.now()), nil
	})
}

// Extend implements botturn.Commands.
func (s *Service) Extend(ctx context.Context, tenant identity.TenantID, owner identity.UserID, bot identity.WorkspaceID, place int) (botturn.Turn, error) {
	if _, err := s.mine(ctx, tenant, owner, bot, place); err != nil {
		return botturn.Turn{}, err
	}
	return s.change(ctx, tenant, bot, place, func(_ context.Context, t botturn.Turn) (botturn.Turn, error) {
		return t.Extend(s.now())
	})
}

// Give implements botturn.Commands.
func (s *Service) Give(ctx context.Context, tenant identity.TenantID, owner identity.UserID, bot identity.WorkspaceID, place int, input botturn.Giving) (botturn.Turn, error) {
	if err := input.Validate(); err != nil {
		return botturn.Turn{}, err
	}
	if _, err := s.mine(ctx, tenant, owner, bot, place); err != nil {
		return botturn.Turn{}, err
	}
	return s.change(ctx, tenant, bot, place, func(ctx context.Context, t botturn.Turn) (botturn.Turn, error) {
		had := t.Now(s.now()).State == botturn.StateTaken
		next, err := t.Give(input.Note, s.now())
		if err != nil || !had {
			return next, err // one that was called off did nothing of what the bot asked for
		}
		asks, err := s.repo.AsksOf(ctx, tenant, bot)
		if err != nil {
			return t, err
		}
		for _, a := range asks {
			if a.Place == place && a.Waits(s.now()) {
				if err := s.answer(ctx, a, botturn.Reply{Done: true, Note: input.Note}); err != nil {
					return t, err
				}
			}
		}
		return next, nil
	})
}

func (s *Service) answer(ctx context.Context, a botturn.Ask, r botturn.Reply) error {
	a = a.Answered(r)
	if err := s.repo.SaveAsk(ctx, a); err != nil {
		return err
	}
	return s.events.Publish(ctx, botturn.NewAnswered(a, s.now()))
}

// Reply implements botturn.Commands. It gives the turn back too, as the bot goes
// on with the same that the person has.
func (s *Service) Reply(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.BotAskID, input botturn.Reply) error {
	if err := input.Validate(); err != nil {
		return err
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Lock(ctx, tenant); err != nil {
			return err
		}
		asks, err := s.repo.AsksFor(ctx, tenant, owner)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(asks, func(a botturn.Ask) bool { return a.ID == id && a.Waits(s.now()) })
		if i < 0 {
			return botturn.ErrNoAsk()
		}
		a := asks[i]
		if _, err := s.workspaces.Get(ctx, tenant, owner, a.Bot); err != nil {
			return botturn.ErrNoAsk()
		}
		if err := s.answer(ctx, a, input); err != nil {
			return err
		}
		was, err := s.turn(ctx, tenant, a.Bot, a.Place)
		if err != nil {
			return err
		}
		next := was.Now(s.now())
		if next.State != botturn.StateBot {
			if next, err = next.Give(input.Note, s.now()); err != nil {
				return err
			}
		}
		if next.Revision == was.Revision {
			return nil
		}
		if err := s.repo.SaveTurn(ctx, next); err != nil {
			return err
		}
		return s.events.Publish(ctx, botturn.NewMoved(next, s.now()))
	})
}

// Follow implements botturn.Commands. A bot asks all the time, so it only takes
// the lock when there is something to write.
func (s *Service) Follow(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID, place int, run botturn.Run) (botturn.Standing, error) {
	if err := run.Validate(); err != nil {
		return botturn.Standing{}, err
	}
	rules, places, err := s.rules(ctx, tenant, bot)
	if isType(err, errx.TypeNotFound) || err == nil && place > places {
		return botturn.Standing{Turn: botturn.Turn{Tenant: tenant, Bot: bot, Place: place, State: botturn.StateBot}}, nil
	} else if err != nil {
		return botturn.Standing{}, err
	}
	t, err := s.turn(ctx, tenant, bot, place)
	if err != nil {
		return botturn.Standing{}, err
	}
	if t.Seen(string(run), s.now()).Revision != t.Revision {
		t, err = s.change(ctx, tenant, bot, place, func(_ context.Context, t botturn.Turn) (botturn.Turn, error) {
			return t.Seen(string(run), s.now()), nil
		})
		if err != nil {
			return botturn.Standing{}, err
		}
	}
	asks, err := s.repo.AsksOf(ctx, tenant, bot)
	if err != nil {
		return botturn.Standing{}, err
	}
	answers := []botturn.Ask{}
	for _, a := range asks {
		if a = a.Now(s.now()); a.Place == place && a.Answer != botturn.AnswerNone {
			answers = append(answers, a)
		}
	}
	return botturn.Standing{Turn: t, Has: true, BotCanAsk: rules.BotCanAsk, Answers: answers}, nil
}

// Stopped implements botturn.Commands.
func (s *Service) Stopped(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID, place int, run botturn.Run) error {
	if err := run.Validate(); err != nil {
		return err
	}
	_, err := s.change(ctx, tenant, bot, place, func(_ context.Context, t botturn.Turn) (botturn.Turn, error) {
		return t.Stopped(string(run), s.now())
	})
	return err
}

// Ask implements botturn.Commands.
func (s *Service) Ask(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID, place int, input botturn.NewAsk) error {
	if err := input.Validate(); err != nil {
		return err
	}
	rules, places, err := s.rules(ctx, tenant, bot)
	if err != nil {
		return err
	}
	if !rules.BotCanAsk || place > places {
		return errx.Forbidden("this bot may not ask for that")
	}
	found, err := s.workspaces.GetMany(ctx, tenant, []identity.WorkspaceID{bot})
	if err != nil {
		return err
	}
	if len(found) == 0 || found[0].Deleted() {
		return noTurns()
	}
	a := input.Ask(botturn.Turn{Tenant: tenant, Bot: bot, Place: place, Owner: found[0].Owner}, s.now())
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Lock(ctx, tenant); err != nil {
			return err
		}
		asks, err := s.repo.AsksOf(ctx, tenant, bot)
		if err != nil {
			return err
		}
		waiting := 0
		for _, x := range asks {
			if x.Lost(s.now()) || x.Same(a) && x.Answer == botturn.AnswerNone {
				if err := s.repo.DeleteAsk(ctx, tenant, x.ID); err != nil {
					return err
				}
			} else if x.Waits(s.now()) {
				waiting++
			}
		}
		if waiting >= botturn.MaxWaiting {
			return errx.Business("too many things wait already for the person in charge; they answer those first")
		}
		if err := s.repo.SaveAsk(ctx, a); err != nil {
			return err
		}
		return s.events.Publish(ctx, botturn.NewAsked(a))
	})
}

// Heard implements botturn.Commands.
func (s *Service) Heard(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID, id identity.BotAskID) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Lock(ctx, tenant); err != nil {
			return err
		}
		asks, err := s.repo.AsksOf(ctx, tenant, bot)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(asks, func(a botturn.Ask) bool { return a.ID == id && a.Now(s.now()).Answer != botturn.AnswerNone }) {
			return botturn.ErrNoAsk()
		}
		return s.repo.DeleteAsk(ctx, tenant, id)
	})
}

// End implements botturn.Commands.
func (s *Service) End(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID) error {
	known, err := s.repo.Turns(ctx, tenant, bot)
	if err != nil {
		return err
	}
	for _, t := range known {
		if _, err := s.change(ctx, tenant, bot, t.Place, func(_ context.Context, t botturn.Turn) (botturn.Turn, error) {
			return t.Gone(s.now()), nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// ForgetOwner implements botturn.Commands.
func (s *Service) ForgetOwner(ctx context.Context, tenant identity.TenantID, owner identity.UserID, bot identity.WorkspaceID) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Lock(ctx, tenant); err != nil {
			return err
		}
		return s.repo.DeleteOwner(ctx, tenant, owner, bot)
	})
}

// ForgetBot implements botturn.Commands.
func (s *Service) ForgetBot(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Lock(ctx, tenant); err != nil {
			return err
		}
		return s.repo.DeleteBot(ctx, tenant, bot)
	})
}

// ForgetRoom implements botturn.Commands.
func (s *Service) ForgetRoom(ctx context.Context, tenant identity.TenantID, room identity.RoomID, bot identity.WorkspaceID) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Lock(ctx, tenant); err != nil {
			return err
		}
		return s.repo.DeleteRoom(ctx, tenant, room, bot)
	})
}

// Of implements botturn.Queries.
func (s *Service) Of(ctx context.Context, tenant identity.TenantID, owner identity.UserID, bot identity.WorkspaceID) ([]botturn.Turn, error) {
	if _, err := s.mine(ctx, tenant, owner, bot, 1); err != nil {
		return nil, err
	}
	_, places, err := s.rules(ctx, tenant, bot)
	if err != nil {
		return nil, err
	}
	known, err := s.repo.Turns(ctx, tenant, bot)
	if err != nil {
		return nil, err
	}
	out := make([]botturn.Turn, places)
	for i := range out {
		out[i] = botturn.Turn{Tenant: tenant, Bot: bot, Place: i + 1, State: botturn.StateBot}
	}
	for _, t := range known {
		if t.Place <= places {
			out[t.Place-1] = t.Now(s.now())
		}
	}
	return out, nil
}

// Asked implements botturn.Queries.
func (s *Service) Asked(ctx context.Context, tenant identity.TenantID, owner identity.UserID) ([]botturn.AskView, error) {
	asks, err := s.repo.AsksFor(ctx, tenant, owner)
	if err != nil {
		return nil, err
	}
	asks = slices.DeleteFunc(asks, func(a botturn.Ask) bool { return !a.Waits(s.now()) })
	if len(asks) == 0 {
		return nil, nil
	}
	ids := make([]identity.WorkspaceID, len(asks))
	for i, a := range asks {
		ids[i] = a.Bot
	}
	slices.SortFunc(ids, func(a, b identity.WorkspaceID) int { return cmp.Compare(a.String(), b.String()) })
	found, err := s.workspaces.GetMany(ctx, tenant, slices.Compact(ids))
	if err != nil {
		return nil, err
	}
	var out []botturn.AskView
	for _, a := range asks {
		i := slices.IndexFunc(found, func(w workspace.Workspace) bool { return w.ID == a.Bot && w.Owner == owner && !w.Deleted() })
		if i >= 0 {
			out = append(out, botturn.AskView{Ask: a, Name: found[i].Name, Handle: found[i].Handle})
		}
	}
	return out, nil
}
