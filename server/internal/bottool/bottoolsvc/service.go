// Package bottoolsvc implements bottool.Commands and bottool.Queries.
package bottoolsvc

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

// Deps are what the service needs.
type Deps struct {
	Repository bottool.Repository
	Workspaces workspace.Queries
	Tx         txn.Runner
	Events     event.Publisher
	Doors      bottool.Doors
	Redirect   string // where people come back to after signing in to a tool
}

// Service orchestrates the use cases of tools.
type Service struct {
	repo       bottool.Repository
	workspaces workspace.Queries
	tx         txn.Runner
	events     event.Publisher
	doors      bottool.Doors
	redirect   string
	now        func() time.Time
}

var (
	_ bottool.Commands = (*Service)(nil)
	_ bottool.Queries  = (*Service)(nil)
)

// New builds the service.
func New(d Deps) *Service {
	return &Service{
		repo: d.Repository, workspaces: d.Workspaces, tx: d.Tx, events: d.Events, doors: d.Doors, redirect: d.Redirect,
		now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
	}
}

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

// Add gives the team one of those that come with Ahoy.
func (s *Service) Add(ctx context.Context, tenant identity.TenantID, by identity.UserID, known string) (bottool.Tool, error) {
	k, err := bottool.KnownBy(known)
	if err != nil {
		return bottool.Tool{}, err
	}
	t := bottool.Tool{Tenant: tenant, Offer: k.Offer, Reviewed: true, AddedBy: by}
	if t.SignIn, t.SignInAt, err = s.signsIn(ctx, k.Offer); err != nil {
		t.SignIn = k.SignIn
	}
	return s.add(ctx, t)
}

// Describe gives the team the one of a server.json.
func (s *Service) Describe(ctx context.Context, tenant identity.TenantID, by identity.UserID, raw string) (bottool.Tool, error) {
	t, err := s.Preview(ctx, raw)
	if err != nil {
		return t, err
	}
	t.Tenant, t.AddedBy = tenant, by
	return s.add(ctx, t)
}

func (s *Service) add(ctx context.Context, t bottool.Tool) (bottool.Tool, error) {
	t.ID, t.AddedAt = identity.NewBotToolID(), s.now()
	return t, s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Lock(ctx, t.Tenant); err != nil {
			return err
		}
		have, err := s.repo.Tools(ctx, t.Tenant)
		if err != nil {
			return err
		}
		if len(have) >= bottool.MaxTools {
			return errx.Business("this server has as many tools as it can; remove one that no bot uses")
		}
		if err := s.repo.Create(ctx, t); err != nil {
			return err
		}
		return s.events.Publish(ctx, bottool.NewAdded(t))
	})
}

// Remove takes a tool from the team and from every bot.
func (s *Service) Remove(ctx context.Context, tenant identity.TenantID, by identity.UserID, id identity.BotToolID) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		t, err := s.held(ctx, tenant, id)
		if err != nil {
			return err
		}
		if err := s.repo.Delete(ctx, tenant, id); err != nil {
			return err
		}
		return s.events.Publish(ctx, bottool.NewRemoved(t, by, s.now()))
	})
}

// held takes the lock and returns a tool.
func (s *Service) held(ctx context.Context, tenant identity.TenantID, id identity.BotToolID) (bottool.Tool, error) {
	if err := s.repo.Lock(ctx, tenant); err != nil {
		return bottool.Tool{}, err
	}
	all, err := s.repo.Tools(ctx, tenant)
	if err != nil {
		return bottool.Tool{}, err
	}
	i := slices.IndexFunc(all, func(t bottool.Tool) bool { return t.ID == id })
	if i < 0 {
		return bottool.Tool{}, bottool.NotFound()
	}
	return all[i], nil
}

// mine refuses a workspace that is not a bot of owner.
func (s *Service) mine(ctx context.Context, tenant identity.TenantID, owner identity.UserID, bot identity.WorkspaceID) error {
	w, err := s.workspaces.Get(ctx, tenant, owner, bot)
	if err != nil {
		return err
	}
	if !w.Bot {
		return errx.Business("only a bot is given tools; an agent has those of its own program")
	}
	return nil
}

// Connect gives a tool to a bot, or changes the access it has.
func (s *Service) Connect(ctx context.Context, tenant identity.TenantID, owner identity.UserID, bot identity.WorkspaceID, id identity.BotToolID, input bottool.Connect) (bottool.View, error) {
	if err := input.Validate(); err != nil {
		return bottool.View{}, err
	}
	var out bottool.View
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		t, err := s.held(ctx, tenant, id)
		if err != nil {
			return err
		}
		// Under the lock, so that a bot that changed hands is not given a key after
		// those of its former owner were taken from it.
		if err := s.mine(ctx, tenant, owner, bot); err != nil {
			return err
		}
		have, err := s.repo.Connections(ctx, tenant, bot)
		if err != nil {
			return err
		}
		c, err := place(have, tenant, bot, id)
		if err != nil {
			return err
		}
		was := c.Rules.Mode
		if c, err = c.Take(t.Offer, owner, input, s.now()); err != nil {
			return err
		}
		out = bottool.View{Tool: t, Connected: &c}
		if err := s.repo.Update(ctx, c); err != nil {
			return err
		}
		if c.Rules.Mode != was {
			if err := s.ruled(ctx, t, c, owner); err != nil {
				return err
			}
		}
		return s.events.Publish(ctx, bottool.NewConnected(t, bot, owner, c.UpdatedAt))
	})
	return out, err
}

// place returns the connection of a bot to a tool, or a new one if it has room.
func place(have []bottool.Connection, tenant identity.TenantID, bot identity.WorkspaceID, id identity.BotToolID) (bottool.Connection, error) {
	if i := slices.IndexFunc(have, func(c bottool.Connection) bool { return c.Tool == id }); i >= 0 {
		return have[i], nil
	}
	if len(have) >= bottool.MaxConnections {
		return bottool.Connection{}, errx.Business("this bot has as many tools as it can; remove one first")
	}
	return bottool.Connection{
		Tenant: tenant, Bot: bot, Tool: id, Actions: []bottool.Action{},
		Rules: bottool.Rules{Mode: bottool.ModeAsk, Exceptions: map[string]bottool.Permit{}},
	}, nil
}

// Disconnect takes a tool from a bot.
func (s *Service) Disconnect(ctx context.Context, tenant identity.TenantID, owner identity.UserID, bot identity.WorkspaceID, id identity.BotToolID) error {
	if err := s.mine(ctx, tenant, owner, bot); err != nil {
		return err
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		t, err := s.held(ctx, tenant, id)
		if err != nil {
			return err
		}
		return s.take(ctx, t, bot, owner)
	})
}

func (s *Service) take(ctx context.Context, t bottool.Tool, bot identity.WorkspaceID, by identity.UserID) error {
	if err := s.repo.Remove(ctx, t.Tenant, bot, t.ID); err != nil {
		return err
	}
	return s.events.Publish(ctx, bottool.NewDisconnected(t, bot, by, s.now()))
}

// Note keeps what a bot told of a tool.
func (s *Service) Note(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID, report bottool.Report) (bool, error) {
	if err := report.Validate(); err != nil {
		return false, err
	}
	news := false
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Lock(ctx, tenant); err != nil {
			return err
		}
		have, err := s.repo.Connections(ctx, tenant, bot)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(have, func(c bottool.Connection) bool { return c.Tool == report.Tool })
		if i < 0 {
			return nil
		}
		var c bottool.Connection
		if c, news = have[i].Note(report, s.now()); !news {
			return nil
		}
		return s.repo.Update(ctx, c)
	})
	return news, err
}

// ForgetBot deletes what a deleted bot had.
func (s *Service) ForgetBot(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID) error {
	return s.forget(ctx, tenant, bot, func(bottool.Connection) bool { return true })
}

// ForgetKeys disconnects what a bot used with a secret that from wrote, or as from.
func (s *Service) ForgetKeys(ctx context.Context, tenant identity.TenantID, from identity.UserID, bot identity.WorkspaceID) error {
	if err := s.forget(ctx, tenant, bot, func(c bottool.Connection) bool { return c.KeyBy == from }); err != nil {
		return err
	}
	return s.drop(ctx, tenant, bot, func(c bottool.Call) bool { return c.Owner == from })
}

func (s *Service) forget(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID, goes func(bottool.Connection) bool) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Lock(ctx, tenant); err != nil {
			return err
		}
		have, err := s.repo.Connections(ctx, tenant, bot)
		if err != nil {
			return err
		}
		for _, c := range have {
			if !goes(c) {
				continue
			}
			if err := s.repo.Remove(ctx, tenant, bot, c.Tool); err != nil {
				return err
			}
		}
		return nil
	})
}

// List returns the tools of the team with the bots that have each.
func (s *Service) List(ctx context.Context, tenant identity.TenantID) ([]bottool.Used, error) {
	all, err := s.repo.Tools(ctx, tenant)
	if err != nil {
		return nil, err
	}
	bots, err := s.repo.Bots(ctx, tenant)
	if err != nil {
		return nil, err
	}
	var ids []identity.WorkspaceID
	for _, of := range bots {
		ids = append(ids, of...)
	}
	names := map[identity.WorkspaceID]string{}
	if len(ids) > 0 {
		found, err := s.workspaces.GetMany(ctx, tenant, ids)
		if err != nil {
			return nil, err
		}
		for _, w := range found {
			if w.DeletedAt == nil {
				names[w.ID] = w.Name
			}
		}
	}
	out := make([]bottool.Used, len(all))
	for i, t := range all {
		out[i] = bottool.Used{Tool: t}
		for _, b := range bots[t.ID] {
			if names[b] != "" {
				out[i].Bots = append(out[i].Bots, names[b])
			}
		}
		slices.Sort(out[i].Bots)
	}
	return out, nil
}

// Of returns the tools of the team, with what a bot has of each.
func (s *Service) Of(ctx context.Context, tenant identity.TenantID, owner identity.UserID, bot identity.WorkspaceID) ([]bottool.View, error) {
	if err := s.mine(ctx, tenant, owner, bot); err != nil {
		return nil, err
	}
	all, have, err := s.read(ctx, tenant, bot)
	if err != nil {
		return nil, err
	}
	out := make([]bottool.View, len(all))
	for i, t := range all {
		out[i] = bottool.View{Tool: t}
		if c, ok := have[t.ID]; ok {
			out[i].Connected = &c
		}
	}
	return out, nil
}

// Kit returns what a bot has, after renewing what is about to end.
func (s *Service) Kit(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID, ruled bool) (bottool.Kit, error) {
	all, have, err := s.read(ctx, tenant, bot)
	if err != nil {
		return bottool.Kit{}, err
	}
	var out bottool.Kit
	if out.News, err = s.renew(ctx, have); err != nil {
		return out, err
	}
	for _, t := range all {
		c, ok := have[t.ID]
		switch {
		case ok && !ruled && !c.Rules.Free():
			news, err := s.outdated(ctx, c)
			if err != nil {
				return out, err
			}
			out.News = out.News || news
		case ok:
			out.Items = append(out.Items, c.Access(t))
		}
	}
	if ruled {
		if out.Calls, err = s.decided(ctx, tenant, bot); err != nil {
			return out, err
		}
	}
	// By id: their names may repeat, and the program of the bot tells them apart
	// by their place among those with the same one.
	slices.SortFunc(out.Items, func(a, b bottool.Access) int { return cmp.Compare(a.Tool.String(), b.Tool.String()) })
	return out, nil
}

func (s *Service) read(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID) ([]bottool.Tool, map[identity.BotToolID]bottool.Connection, error) {
	all, err := s.repo.Tools(ctx, tenant)
	if err != nil {
		return nil, nil, err
	}
	found, err := s.repo.Connections(ctx, tenant, bot)
	if err != nil {
		return nil, nil, err
	}
	have := make(map[identity.BotToolID]bottool.Connection, len(found))
	for _, c := range found {
		have[c.Tool] = c
	}
	return all, have, nil
}
