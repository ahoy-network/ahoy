package bottoolsvc

import (
	"cmp"
	"context"
	"maps"
	"slices"

	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Rule changes what a bot may do with a tool.
func (s *Service) Rule(ctx context.Context, tenant identity.TenantID, owner identity.UserID, bot identity.WorkspaceID, id identity.BotToolID, input bottool.Ruling) (bottool.View, error) {
	if err := input.Validate(); err != nil {
		return bottool.View{}, err
	}
	if err := s.mine(ctx, tenant, owner, bot); err != nil {
		return bottool.View{}, err
	}
	var out bottool.View
	return out, s.tx.Do(ctx, func(ctx context.Context) error {
		t, c, err := s.connected(ctx, tenant, bot, id)
		if err != nil {
			return err
		}
		// Under the lock, as in Connect.
		if err := s.mine(ctx, tenant, owner, bot); err != nil {
			return err
		}
		c.Rules = c.Rules.With(input)
		if err := c.Rules.Validate(); err != nil {
			return err
		}
		out = bottool.View{Tool: t, Connected: &c}
		if err := s.repo.Update(ctx, c); err != nil {
			return err
		}
		return s.ruled(ctx, t, c, owner)
	})
}

// ruled tells that the rules are others. What waits and is not possible any more
// goes.
func (s *Service) ruled(ctx context.Context, t bottool.Tool, c bottool.Connection, by identity.UserID) error {
	calls, err := s.repo.CallsOf(ctx, t.Tenant, c.Bot)
	if err != nil {
		return err
	}
	for _, x := range calls {
		waits := x.State == bottool.CallAsked || x.State == bottool.CallApproved
		if x.Tool != t.ID || !waits || c.Rules.Allowed(t).Of(c.Action(t, x.Action)) != bottool.PermitNever {
			continue
		}
		if err := s.repo.DeleteCall(ctx, t.Tenant, x.ID); err != nil {
			return err
		}
	}
	return s.events.Publish(ctx, bottool.NewRuled(t, c.Bot, by, s.now()))
}

// connected takes the lock and returns a tool that a bot has.
func (s *Service) connected(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID, id identity.BotToolID) (bottool.Tool, bottool.Connection, error) {
	t, err := s.held(ctx, tenant, id)
	if err != nil {
		return t, bottool.Connection{}, err
	}
	have, err := s.repo.Connections(ctx, tenant, bot)
	if err != nil {
		return t, bottool.Connection{}, err
	}
	i := slices.IndexFunc(have, func(c bottool.Connection) bool { return c.Tool == id })
	if i < 0 {
		return t, bottool.Connection{}, bottool.NotFound()
	}
	return t, have[i], nil
}

// Ask leaves something for the owner of a bot to decide.
func (s *Service) Ask(ctx context.Context, tenant identity.TenantID, owner identity.UserID, bot identity.WorkspaceID, ask bottool.Ask) error {
	if err := ask.Validate(); err != nil {
		return err
	}
	call, err := ask.Call(tenant, bot, owner, s.now())
	if err != nil {
		return err
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		t, c, err := s.connected(ctx, tenant, bot, ask.Tool)
		if err != nil {
			return err
		}
		if err := s.mine(ctx, tenant, owner, bot); err != nil {
			return err
		}
		if c.Rules.Allowed(t).Of(c.Action(t, ask.Action)) == bottool.PermitNever {
			return errx.Forbidden("this bot may not do that with " + t.Title)
		}
		calls, err := s.repo.CallsOf(ctx, tenant, bot)
		if err != nil {
			return err
		}
		waiting := 0
		for _, x := range calls {
			if x.State != bottool.CallAsked || x.Over(s.now()) {
				continue
			}
			if x.Same(call) {
				return nil
			}
			waiting++
		}
		if waiting >= bottool.MaxWaiting {
			return errx.Business("too many things wait already for the person in charge; they decide those first")
		}
		if err := s.repo.AddCall(ctx, call); err != nil {
			return err
		}
		return s.events.Publish(ctx, bottool.NewCallAsked(t, call))
	})
}

// Decide says whether a bot may do what it asked.
func (s *Service) Decide(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.BotToolCallID, d bottool.Decision) error {
	if err := d.Validate(); err != nil {
		return err
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Lock(ctx, tenant); err != nil {
			return err
		}
		calls, err := s.repo.CallsFor(ctx, tenant, owner)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(calls, func(c bottool.Call) bool { return c.ID == id })
		if i < 0 || calls[i].State != bottool.CallAsked || calls[i].Over(s.now()) {
			return bottool.ErrNoCall()
		}
		call := calls[i]
		if s.mine(ctx, tenant, owner, call.Bot) != nil {
			return bottool.ErrNoCall()
		}
		t, c, err := s.connected(ctx, tenant, call.Bot, call.Tool)
		if err != nil {
			return err
		}
		if c.Rules.Allowed(t).Of(c.Action(t, call.Action)) == bottool.PermitNever {
			return bottool.ErrNoCall()
		}
		if d.Always {
			if c.Action(t, call.Action).Kind() == bottool.KindDelete {
				return errx.Validation("what cannot be undone is asked each time").WithDetail("field", "always")
			}
			if c.Rules.Exceptions = maps.Clone(c.Rules.Exceptions); c.Rules.Exceptions == nil {
				c.Rules.Exceptions = map[string]bottool.Permit{}
			}
			c.Rules.Exceptions[call.Action] = bottool.PermitFree
			if err := c.Rules.Validate(); err != nil {
				return err
			}
			if err := s.repo.Update(ctx, c); err != nil {
				return err
			}
			if err := s.ruled(ctx, t, c, owner); err != nil {
				return err
			}
		}
		next, goes := call.Decide(d)
		if goes {
			err = s.repo.UpdateCall(ctx, next)
		} else {
			err = s.repo.DeleteCall(ctx, tenant, id)
		}
		if err != nil {
			return err
		}
		return s.events.Publish(ctx, bottool.NewCallDecided(t, next, s.now()))
	})
}

// Start lets a bot do something that was approved, once.
func (s *Service) Start(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID, id identity.BotToolCallID) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		c, err := s.call(ctx, tenant, bot, id)
		if err != nil {
			return err
		}
		if c.State != bottool.CallApproved || c.Over(s.now()) {
			return bottool.ErrNoCall()
		}
		c.State, c.StartedAt = bottool.CallRunning, s.now()
		return s.repo.UpdateCall(ctx, c)
	})
}

// End deletes what a bot is done with.
func (s *Service) End(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID, id identity.BotToolCallID) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		c, err := s.call(ctx, tenant, bot, id)
		if err != nil {
			return err
		}
		if c.State != bottool.CallRunning && c.State != bottool.CallRefused {
			return bottool.ErrNoCall()
		}
		return s.repo.DeleteCall(ctx, tenant, id)
	})
}

// call takes the lock and returns a request of a bot.
func (s *Service) call(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID, id identity.BotToolCallID) (bottool.Call, error) {
	if err := s.repo.Lock(ctx, tenant); err != nil {
		return bottool.Call{}, err
	}
	calls, err := s.repo.CallsOf(ctx, tenant, bot)
	if err != nil {
		return bottool.Call{}, err
	}
	i := slices.IndexFunc(calls, func(c bottool.Call) bool { return c.ID == id })
	if i < 0 {
		return bottool.Call{}, bottool.ErrNoCall()
	}
	return calls[i], nil
}

// Asked returns what the bots of someone wait for, from the oldest.
func (s *Service) Asked(ctx context.Context, tenant identity.TenantID, owner identity.UserID) ([]bottool.CallView, error) {
	calls, err := s.repo.CallsFor(ctx, tenant, owner)
	if err != nil {
		return nil, err
	}
	calls = slices.DeleteFunc(calls, func(c bottool.Call) bool { return c.State != bottool.CallAsked || c.Over(s.now()) })
	if len(calls) == 0 {
		return nil, nil
	}
	ids := make([]identity.WorkspaceID, len(calls))
	for i, c := range calls {
		ids[i] = c.Bot
	}
	slices.SortFunc(ids, func(a, b identity.WorkspaceID) int { return cmp.Compare(a.String(), b.String()) })
	found, err := s.workspaces.GetMany(ctx, tenant, slices.Compact(ids))
	if err != nil {
		return nil, err
	}
	var out []bottool.CallView
	for _, w := range found {
		if w.Owner != owner || w.DeletedAt != nil {
			continue
		}
		tools, have, err := s.read(ctx, tenant, w.ID)
		if err != nil {
			return nil, err
		}
		for _, c := range calls {
			i := slices.IndexFunc(tools, func(t bottool.Tool) bool { return t.ID == c.Tool })
			if c.Bot != w.ID || i < 0 {
				continue
			}
			kind := have[c.Tool].Action(tools[i], c.Action).Kind()
			out = append(out, bottool.CallView{Call: c, Title: tools[i].Title, Name: w.Name, Handle: w.Handle, Kind: kind, Always: kind != bottool.KindDelete})
		}
	}
	slices.SortStableFunc(out, func(a, b bottool.CallView) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID.String(), b.ID.String()))
	})
	return out, nil
}

// decided returns what a bot has to go on with, and deletes what is from too
// long ago.
func (s *Service) decided(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID) ([]bottool.Call, error) {
	calls, err := s.repo.CallsOf(ctx, tenant, bot)
	if err != nil {
		return nil, err
	}
	old := func(c bottool.Call) bool { return c.Over(s.now()) }
	if slices.ContainsFunc(calls, old) {
		if err := s.drop(ctx, tenant, bot, old); err != nil {
			return nil, err
		}
	}
	return slices.DeleteFunc(calls, func(c bottool.Call) bool { return old(c) || !c.Goes(s.now()) }), nil
}

// ForgetRoom forgets what a bot asked in a room that it left.
func (s *Service) ForgetRoom(ctx context.Context, tenant identity.TenantID, room identity.RoomID, bot identity.WorkspaceID) error {
	return s.drop(ctx, tenant, bot, func(c bottool.Call) bool { return c.Room == room })
}

func (s *Service) drop(ctx context.Context, tenant identity.TenantID, bot identity.WorkspaceID, goes func(bottool.Call) bool) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Lock(ctx, tenant); err != nil {
			return err
		}
		calls, err := s.repo.CallsOf(ctx, tenant, bot)
		if err != nil {
			return err
		}
		for _, c := range calls {
			if !goes(c) {
				continue
			}
			if err := s.repo.DeleteCall(ctx, tenant, c.ID); err != nil {
				return err
			}
		}
		return nil
	})
}

// outdated notes that a bot cannot be given a tool, and says whether that is
// news.
func (s *Service) outdated(ctx context.Context, c bottool.Connection) (bool, error) {
	if c.State == bottool.StateOutdated {
		return false, nil
	}
	return true, s.tx.Do(ctx, func(ctx context.Context) error {
		_, now, err := s.connected(ctx, c.Tenant, c.Bot, c.Tool)
		var e *errx.Error
		if errx.As(err, &e) && e.Type == errx.TypeNotFound {
			return nil
		}
		if err != nil || now.Rules.Free() {
			return err
		}
		now.State = bottool.StateOutdated
		return s.repo.Update(ctx, now)
	})
}
